package storeypole_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

const identitySpec = "# sample\n\n## Behavior\n\n### `Value(x: i64) -> i64`\n\n" +
	"- Returns `result == x`\n\n| x | returns |\n| --- | --- |\n| 1 | 1 |\n"

func TestVerifierExamples(t *testing.T) {
	requireZ3(t)
	report := storeypole.Verify(t.Context(), []string{"examples"}, storeypole.VerifyOptions{})
	summary := report.Summary
	if !report.Passed || summary.Specs != 7 || summary.Examples != 59 || summary.Proofs == 0 ||
		summary.StateMachines != 1 || summary.FuzzRuns != 30 || summary.Simulations != 2 {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestVerifierRejectsUnmodeledEffectsAndMissingExports(t *testing.T) {
	tests := []struct {
		name   string
		source string
		stage  string
		want   string
	}{
		{"signature", "func Value(x int32) int64 { return int64(x) }", "export", "expected int64"},
		{"uncovered export", "func Value(x int64) int64 { return x }; func Extra() {}", "export", "missing a specification"},
		{"unreachable helper effect", `import "os"; func Value(x int64) int64 { return x }; func unused() { os.Exit(1) }`, "capabilities", "os.Exit"},
		{"indirect effect", `import "os"; func Value(x int64) int64 { return helper(x) }; func helper(x int64) int64 { os.Exit(1); return x }`, "capabilities", "os.Exit"},
		{"dynamic call", `func Value(x int64) int64 { return helper(func() int64 { return x }) }; func helper(f func() int64) int64 { return f() }`, "capabilities", "unsupported"},
		{"global read", "var q int64; func Value(x int64) int64 { return q }", "capabilities", "mutable global"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := samplePackage(t, identitySpec, tt.source)
			report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{Z3: "unavailable-z3"})
			diagnostic := rejected(t, report, tt.stage)
			if !strings.Contains(diagnostic.Message, tt.want) {
				t.Errorf("diagnostic = %+v, want %q", diagnostic, tt.want)
			}
		})
	}
}

func TestVerifierEmitsDecodedCounterexamples(t *testing.T) {
	requireZ3(t)
	tests := []struct{ name, spec, code, stage, message string }{
		{"false postcondition", strings.Replace(identitySpec, "result == x", "result > x", 1), "func Value(x int64) int64 { return x }", "proof", "postcondition falsified"},
		{"overflow", identitySpec, "func Value(x int64) int64 { return x + 1 }", "proof", "must fit in i64"},
		{"incorrect example", strings.Replace(identitySpec, "| 1 | 1 |", "| 1 | 2 |", 1), "func Value(x int64) int64 { return x }", "scenario", "example cannot safely produce"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := samplePackage(t, tt.spec, tt.code)
			diagnostic := rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), tt.stage)
			if diagnostic.Witness == nil || !strings.Contains(diagnostic.Message, tt.message) {
				t.Fatalf("unexpected counterexample: %+v", diagnostic)
			}
			if _, ok := diagnostic.Witness.Inputs["x"].(int64); !ok {
				t.Errorf("expected a decoded signed integer, got %#v", diagnostic.Witness.Inputs)
			}
		})
	}
}

func TestVerifierHandlesErrorNilnessAndHelperCalls(t *testing.T) {
	requireZ3(t)
	spec := "# sample\n\n## Permissions\n- Only: `alloc`\n\n## Behavior\n\n" +
		"### `Value(x: i64) -> (i64, error)`\n\n" +
		"- Returns `result == x`\n- Returns `(err == nil) == (x >= 0)`\n\n" +
		"| x | returns | error |\n| --- | --- | --- |\n| 1 | 1 | nil |\n| -1 | -1 | non_nil |\n"
	source := `import "errors"
func Value(x int64) (int64, error) { return helper(x) }
func helper(x int64) (int64, error) {
	if x < 0 { return x, errors.New("negative") }
	return x, nil
}`
	var tests bytes.Buffer
	if err := storeypole.Generate(&tests, "sample", strings.NewReader(spec)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tests.String(), "got != -1 || err == nil") {
		t.Fatalf("missing generated non-nil example:\n%s", tests.String())
	}
	dir := samplePackage(t, spec, source)
	if report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}); !report.Passed || report.Summary.Examples != 2 {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestVerifierEstablishesCalleePreconditions(t *testing.T) {
	requireZ3(t)
	spec := identitySpec + "\n### `Constrained(x: i64) -> i64`\n\n- Given `x > 0`\n" +
		"- Returns `result == x`\n\n| x | returns |\n| --- | --- |\n| 1 | 1 |\n"
	source := "func Value(x int64) int64 { return Constrained(x) }; func Constrained(x int64) int64 { return x }"
	diagnostic := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{}), "proof")
	if !strings.Contains(diagnostic.Message, "call must satisfy the preconditions of Constrained") {
		t.Fatalf("unexpected diagnostic: %+v", diagnostic)
	}
}

func requireZ3(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("z3"); err != nil {
		t.Skip("Z3 is not installed")
	}
}

func samplePackage(t *testing.T, spec, source string) string {
	t.Helper()
	dir := t.TempDir()
	for name, input := range map[string]string{
		"go.mod": "module example.com/sample\n\ngo 1.24.0\n", "sample.go.v.md": spec, "sample.go": "package sample\n" + source + "\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(input), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func rejected(t *testing.T, report storeypole.Report, stage string) storeypole.Diagnostic {
	t.Helper()
	if report.Passed || report.Stage != stage || len(report.Diagnostics) != 1 {
		t.Fatalf("want one %s diagnostic, got %+v", stage, report)
	}
	return report.Diagnostics[0]
}
