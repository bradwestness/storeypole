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

func TestBehaviorExpectedFailureSpecimenVerdicts(t *testing.T) {
	requireZ3(t)
	base := "# sample/negative\n## Behavior\n### `WithinLimit(value: i64) -> bool`\n" +
		"- Returns `result == (value <= 7)`\n\n| value | returns |\n| --- | --- |\n| 6 | true |\n| 7 | true |\n| 8 | false |\n"
	badCode := "func WithinLimit(value int64) bool { return value < 7 }"
	goodCode := "func WithinLimit(value int64) bool { return value <= 7 }"

	matching := base + "\n## Expect Failure\n- Stage: `proof`\n- Contains: `postcondition falsified`\n"
	dir := samplePackage(t, matching, badCode)
	if report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}); !report.Passed {
		t.Fatalf("expected matching ## Behavior negative specimen to pass: %+v", report)
	}

	wrongStage := base + "\n## Expect Failure\n- Stage: `scenario`\n"
	dirWrong := samplePackage(t, wrongStage, badCode)
	rejected(t, storeypole.Verify(t.Context(), []string{dirWrong}, storeypole.VerifyOptions{}), "proof")

	dirPass := samplePackage(t, matching, goodCode)
	d := rejected(t, storeypole.Verify(t.Context(), []string{dirPass}, storeypole.VerifyOptions{}), "proof")
	if !strings.Contains(d.Message, "expected failure at proof") {
		t.Fatalf("expected unexpected-pass diagnostic: %+v", d)
	}
}

func TestNegativeBehaviorSpecimenCannotBeImportedOrBound(t *testing.T) {
	requireZ3(t)
	consumer := "# consumer\n## Imports\n- `bad/bad.go.v.md`\n## Behavior\n### `Value(x: i64) -> i64`\n- Returns `result == x`\n"
	dir := samplePackage(t, consumer, "func Value(x int64) int64 { return x }")
	specimen := "# bad\n## Expect Failure\n- Stage: `proof`\n## Behavior\n### `Fail(x: i64) -> bool`\n- Returns `result`\n"
	writeDependencySpec(t, dir, "bad/bad.go.v.md", specimen)
	writeDependencySpec(t, dir, "bad/bad.go", "package bad\nfunc Fail(x int64) bool { return false }\n")
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), "dependencies")
	if !strings.Contains(d.Message, "negative specimen") {
		t.Fatalf("expected negative specimen import rejection: %+v", d)
	}
}

func TestInconclusiveSolverOutcomeCannotSatisfyExpectFailure(t *testing.T) {
	spec := "# sample/inconclusive\n## Expect Failure\n- Stage: `proof`\n## Behavior\n" +
		"### `Check(x: i64) -> bool`\n- Returns `result`\n"
	dir := samplePackage(t, spec, "func Check(x int64) bool { return false }")
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{Z3: "/nonexistent/z3-missing"}), "tool")
	if !strings.Contains(d.Message, "z3") {
		t.Fatalf("expected tool error when solver is unavailable: %+v", d)
	}
}
