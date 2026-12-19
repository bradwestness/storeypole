package storeypole_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestGoErrorTypedNilVariableAndCustomStructErrors(t *testing.T) {
	requireZ3(t)
	spec := "# errors\n## Permissions\n- Only: `alloc`\n## Behavior\n" +
		"### `Check(n: i64) -> (i64, error)`\n" +
		"- Returns `result == n`\n" +
		"- Returns `(err == nil) == (n > 0)`\n\n" +
		"| n | returns | error |\n| --- | --- | --- |\n| 1 | 1 | nil |\n| 0 | 0 | non_nil |\n| -1 | -1 | non_nil |\n"
	source := `type customErr struct { code int64 }
func (*customErr) Error() string { return "custom" }
func Check(n int64) (int64, error) {
	var e *customErr
	if n < 0 {
		e = &customErr{code: n}
	}
	if n <= 0 {
		return n, e
	}
	if e != nil {
		return n, e
	}
	return n, nil
}`
	dir := samplePackage(t, spec, source)
	report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 3 {
		t.Fatalf("typed-nil variable and custom struct error failed: %+v", report)
	}

	pureSpec := strings.Replace(spec, "- Only: `alloc`", "- Only: `pure`", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, pureSpec, source)}, storeypole.VerifyOptions{}), "capabilities")
	if !strings.Contains(d.Message, "alloc") {
		t.Fatalf("expected alloc permission error for non-empty error struct, got %+v", d)
	}

	wrongSpec := strings.Replace(spec, "(err == nil) == (n > 0)", "(err == nil) == (n >= 0)", 1)
	d = rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, wrongSpec, source)}, storeypole.VerifyOptions{}), "proof")
	if d.Witness == nil || d.Witness.Inputs["n"] != int64(0) {
		t.Fatalf("expected proof counterexample at typed-nil input 0, got %+v", d)
	}
}

func TestGoValueReceiverCustomError(t *testing.T) {
	requireZ3(t)
	spec := "# valerr\n## Behavior\n### `Fail(n: i64) -> (i64, error)`\n" +
		"- Returns `result == n`\n- Returns `(err == nil) == (n > 0)`\n\n" +
		"| n | returns | error |\n| --- | --- | --- |\n| 2 | 2 | nil |\n| 0 | 0 | non_nil |\n"
	source := `type valErr struct{}
func (valErr) Error() string { return "val" }
func Fail(n int64) (int64, error) {
	if n <= 0 {
		return n, valErr{}
	}
	return n, nil
}`
	dir := samplePackage(t, spec, source)
	if report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}); !report.Passed {
		t.Fatalf("value-receiver custom error failed: %+v", report)
	}
}

func TestCrossPackageErrorBoundaryAndContractIsolation(t *testing.T) {
	requireZ3(t)
	providerCode := `package provider

type E struct{}

func (*E) Error() string { return "E" }

func Classify(n int64) (int64, error) {
	if n < 0 {
		return n, &E{}
	}
	if n == 0 {
		var typedNil *E
		return n, typedNil
	}
	return n, nil
}
`
	providerSpec := "# provider\n## Behavior\n### `Classify(n: i64) -> (i64, error)`\n" +
		"- Returns `result == n`\n- Returns `(err == nil) == (n > 0)`\n\n" +
		"| n | returns | error |\n| --- | --- | --- |\n| 1 | 1 | nil |\n| 0 | 0 | non_nil |\n| -1 | -1 | non_nil |\n"

	consumerSpec := "# consumer\n## Imports\n- `provider` from `provider/provider.go.v.md`\n## Behavior\n" +
		"### `Forward(n: i64) -> (i64, error)`\n" +
		"- Returns `result == n`\n- Returns `(err == nil) == (n > 0)`\n\n" +
		"| n | returns | error |\n| --- | --- | --- |\n| 1 | 1 | nil |\n| 0 | 0 | non_nil |\n| -1 | -1 | non_nil |\n"
	consumerCode := `import "example.com/sample/provider"
func Forward(n int64) (int64, error) { return provider.Classify(n) }`

	dir := samplePackage(t, consumerSpec, consumerCode)
	writeDependencySpec(t, dir, "provider/provider.go", providerCode)
	writeDependencySpec(t, dir, "provider/provider.go.v.md", providerSpec)

	report := storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Specs != 2 || report.Summary.Examples != 6 {
		t.Fatalf("cross-package error boundary failed: %+v", report)
	}

	// Weaken provider's contract without changing provider.go: consumer MUST fail at proof
	// because it may rely only on provider's imported verification contract, not its Go body.
	weakProvider := strings.Replace(providerSpec, "- Returns `(err == nil) == (n > 0)`", "- When `n > 0`, returns `err == nil`", 1)
	writeDependencySpec(t, dir, "provider/provider.go.v.md", weakProvider)
	if provReport := storeypole.Verify(t.Context(), []string{filepath.Join(dir, "provider")}, storeypole.VerifyOptions{}); !provReport.Passed {
		t.Fatalf("weakened provider should still pass on its own: %+v", provReport)
	}
	d := rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}), "proof")
	if d.Target != "Forward" || d.Witness == nil {
		t.Fatalf("expected consumer proof failure relying only on imported contract, got %+v", d)
	}
}
