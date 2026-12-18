package storeypole_test

import (
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestNativeTestSpecExecutesOnlyPairedTestFunctions(t *testing.T) {
	requireZ3(t)
	dir := samplePackage(t, identitySpec, "func Value(x int64) int64 { return x }")
	const suite = "# test/suite\n## Tests\n### `checkIdentity() -> bool`\n"
	writeDependencySpec(t, dir, "case_test.go.v.md", suite)
	writeDependencySpec(t, dir, "case_test.go", "package sample\nfunc checkIdentity() bool { return Value(42) == 42 }\n")
	options := storeypole.VerifyOptions{}
	if got := storeypole.Verify(t.Context(), []string{dir}, options); !got.Passed || got.Summary.Examples != 2 {
		t.Fatalf("expected production example and test suite to pass: %+v", got)
	}
	writeDependencySpec(t, dir, "case_test.go", "package sample\nfunc checkIdentity() bool { return false }\n")
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "scenario")
	if d.Witness == nil || d.Witness.Actual != false {
		t.Fatalf("expected failing native bool test witness: %+v", d)
	}
}

func TestNativeExpectedFailureMatchesStageAndMessage(t *testing.T) {
	requireZ3(t)
	dir := samplePackage(t, identitySpec, "func Value(x int64) int64 { return x }")
	spec := "# test/negative\n## Expect Failure\n- Stage: `proof`\n- Contains: `postcondition falsified`\n" +
		"## Tests\n### `checkFailure() -> bool`\n- Returns `result`\n"
	writeDependencySpec(t, dir, "negative_test.go.v.md", spec)
	writeDependencySpec(t, dir, "negative_test.go", "package sample\nfunc checkFailure() bool { return false }\n")
	options := storeypole.VerifyOptions{}
	if report := storeypole.Verify(t.Context(), []string{dir}, options); !report.Passed {
		t.Fatalf("expected negative proof test to pass: %+v", report)
	}
	writeDependencySpec(t, dir, "negative_test.go.v.md", strings.Replace(spec, "postcondition falsified", "different message", 1))
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "proof")
	writeDependencySpec(t, dir, "negative_test.go.v.md", spec)
	writeDependencySpec(t, dir, "negative_test.go", "package sample\nfunc checkFailure() bool { return true }\n")
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "proof")
	if !strings.Contains(d.Message, "expected failure") {
		t.Fatalf("expected unexpected-success diagnostic: %+v", d)
	}
}
