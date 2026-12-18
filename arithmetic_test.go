package storeypole_test

import (
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestCheckedBitwiseContracts(t *testing.T) {
	requireZ3(t)
	spec := "# bitmath\n## Behavior\n### `Value(x: i32, n: i32) -> i32`\n" +
		"- Given `n >= 0`\n- Returns `result == ((x >> n) & 15)`\n" +
		"| x | n | returns |\n| --- | --- | --- |\n| -8 | 2 | 14 |\n| -8 | 32 | 15 |\n| -8 | 2147483647 | 15 |\n"
	code := "func Value(x, n int32) int32 { return (x >> n) & 15 }"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 3 {
		t.Fatalf("unexpected verification report: %+v", report)
	}
}

func TestCheckedDivisionContractRequiresDefinedness(t *testing.T) {
	requireZ3(t)
	spec := "# division\n## Behavior\n### `Value(x: i64) -> i64`\n" +
		"- Returns `result == (if x == 0 then 0 else -3 / x)`\n" +
		"| x | returns |\n| --- | --- |\n| 0 | 0 |\n| 2 | -1 |\n"
	code := "func Value(x int64) int64 { if x == 0 { return 0 }; return -3 / x }"
	dir := samplePackage(t, spec, code)
	if report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}); !report.Passed {
		t.Fatalf("guarded division failed: %+v", report)
	}
	unsafe := strings.Replace(spec, "if x == 0 then 0 else -3 / x", "-3 / x", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, unsafe, code)}, storeypole.VerifyOptions{}), "proof")
	if d.Witness == nil || d.Witness.Inputs["x"] != int64(0) {
		t.Fatalf("expected the division-by-zero witness at x=0, got %+v", d)
	}
}

func TestPreconditionCannotAssumeItsOwnWellDefinedness(t *testing.T) {
	requireZ3(t)
	spec := strings.Replace(identitySpec, "- Returns", "- Given `1 / x > 0`\n- Returns", 1)
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, "func Value(x int64) int64 { return x }")}, storeypole.VerifyOptions{})
	d := rejected(t, report, "proof")
	if d.Witness == nil || d.Witness.Inputs["x"] != int64(0) || !strings.Contains(d.Message, "precondition expression is undefined") {
		t.Fatalf("expected undefined precondition at x=0, got %+v", d)
	}
}

func TestBitVectorOverflowMatchesGo(t *testing.T) {
	requireZ3(t)
	spec := "# bitvector\n## Limits\n- Overflow: bv\n## Behavior\n### `Value(x: i32) -> i32`\n" +
		"- Returns `result == x + 1`\n" +
		"| x | returns |\n| --- | --- |\n| 2147483647 | -2147483648 |\n| -1 | 0 |\n"
	code := "func Value(x int32) int32 { return x + 1 }"
	dir := samplePackage(t, spec, code)
	if report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}); !report.Passed || report.Summary.Examples != 2 {
		t.Fatalf("expected exact i32 wraparound, got %+v", report)
	}
}

func TestUnboundedProofAndNativeExampleUseDeclaredSemantics(t *testing.T) {
	requireZ3(t)
	spec := "# arithmetic\n## Limits\n- Overflow: unbounded\n## Behavior\n### `Value(x: i32) -> i32`\n" +
		"- Returns `result == x + 1`\n| x | returns |\n| --- | --- |\n| 2147483647 | -2147483648 |\n"
	source := "func Value(x int32) int32 { return x + 1 }"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 1 {
		t.Fatalf("expected abstract integer proof and native wraparound example: %+v", report)
	}
}

func TestInstructionBudgetRunsBeforeScenarios(t *testing.T) {
	requireZ3(t)
	spec := "# budget\n## Limits\n- Instructions: 1\n## Behavior\n### `Value(x: i64) -> i64`\n" +
		"- Given `x < 10`\n- Returns `result == x + 1`\n" +
		"#### Scenario: fails\n- When `Value(1)`\n- Then `returns == 4`\n"
	source := "func Value(x int64) int64 { return x + 1 }"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	rejected(t, report, "budget")
}
