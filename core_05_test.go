package storeypole_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestCore05UncheckedDirective(t *testing.T) {
	requireZ3(t)
	code := "func Keep(x int64) int64 { return x }\nfunc Positive(x int64) bool { return x > 0 }\n"

	// Valid - Unchecked: `<reason>` serializes unchecked_reason in AST and counts in summary.
	uncheckedSpec := "# unchecked05\n## Permissions\n- Only: `pure`\n## Behavior\n" +
		"### `Keep(x: i64) -> i64`\n- Unchecked: `migration bridge awaiting contract`\n" +
		"### `Positive(x: i64) -> bool`\n- Returns `result == (x > 0)`\n"
	ast := storeypole.Parse(strings.NewReader(uncheckedSpec))
	if !ast.Passed || ast.SchemaVersion != "verifiedmark-ast/0.5" || ast.Spec.Functions[0].UncheckedReason != "migration bridge awaiting contract" {
		t.Fatalf("unexpected AST for - Unchecked: %+v", ast)
	}
	rawAST, err := json.Marshal(ast)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawAST), `"unchecked_reason":"migration bridge awaiting contract"`) {
		t.Fatalf("missing unchecked_reason in AST JSON: %s", rawAST)
	}

	report := storeypole.Verify(t.Context(), []string{samplePackage(t, uncheckedSpec, code)}, storeypole.VerifyOptions{})
	if !report.Passed || report.SchemaVersion != "verifiedmark-report/0.5" || report.Profile != "verifiedmark-go/0.4" {
		t.Fatalf("expected passing v0.5 report: %+v", report)
	}
	if report.Summary.UncheckedExports != 1 {
		t.Fatalf("expected unchecked_exports == 1, got %+v", report.Summary)
	}
	if report.Summary.StubChecks == nil || report.Summary.StubChecks.Count != 1 || report.Summary.StubChecks.Total != 1 {
		t.Fatalf("expected stub_checks 1/1, got %+v", report.Summary.StubChecks)
	}
}

func TestCore05StrengthAndBalancedBoolRules(t *testing.T) {
	requireZ3(t)
	// Reject malformed, empty, un-backticked, duplicate, and Interface/Tests - Unchecked directives,
	// silent prose, Given-only exports, and unbalanced concrete-only bool examples.
	invalidSpecs := []struct {
		name string
		spec string
	}{
		{"empty unchecked", "# bad\n## Behavior\n### `Keep(x: i64) -> i64`\n- Unchecked: ``\n"},
		{"whitespace unchecked", "# bad\n## Behavior\n### `Keep(x: i64) -> i64`\n- Unchecked: `   `\n"},
		{"unbackticked unchecked", "# bad\n## Behavior\n### `Keep(x: i64) -> i64`\n- Unchecked: plain reason\n"},
		{"missing colon", "# bad\n## Behavior\n### `Keep(x: i64) -> i64`\n- Unchecked `reason`\n"},
		{"duplicate unchecked", "# bad\n## Behavior\n### `Keep(x: i64) -> i64`\n- Unchecked: `one`\n- Unchecked: `two`\n"},
		{"unchecked on interface", "# bad\n## Interface\n### `Keep(x: i64) -> i64`\n- Unchecked: `not allowed`\n"},
		{"unchecked on tests", "# bad\n## Tests\n### `TestKeep() -> bool`\n- Unchecked: `not allowed`\n"},
		{"silent prose export", "# bad\n## Behavior\n### `Keep(x: i64) -> i64`\nOnly prose, no obligation.\n"},
		{"given-only export", "# bad\n## Behavior\n### `Keep(x: i64) -> i64`\n- Given `x > 0`\n"},
		{"unbalanced bool table true only", "# bad\n## Behavior\n### `Positive(x: i64) -> bool`\n| x | returns |\n| --- | --- |\n| 1 | true |\n"},
		{"unbalanced bool table false only", "# bad\n## Behavior\n### `Positive(x: i64) -> bool`\n| x | returns |\n| --- | --- |\n| 0 | false |\n"},
		{"unbalanced bool case only", "# bad\n## Behavior\n### `Positive(x: i64) -> bool`\n#### Case: only true\n- `x`: `1`\n- `returns`: `true`\n"},
	}
	for _, tc := range invalidSpecs {
		t.Run(tc.name, func(t *testing.T) {
			if got := storeypole.ParseCore(strings.NewReader(tc.spec)); got.Passed {
				t.Fatalf("ParseCore accepted invalid spec %q", tc.name)
			}
			if got := storeypole.Parse(strings.NewReader(tc.spec)); got.Passed {
				t.Fatalf("Parse accepted invalid spec %q", tc.name)
			}
		})
	}

	// Balanced concrete-only bool examples pass parse and vacuity.
	balanced := "# balanced\n## Permissions\n- Only: `pure`\n## Behavior\n" +
		"### `Positive(x: i64) -> bool`\n| x | returns |\n| --- | --- |\n| 1 | true |\n| 0 | false |\n"
	balancedReport := storeypole.Verify(t.Context(), []string{samplePackage(t, balanced, "func Positive(x int64) bool { return x > 0 }")}, storeypole.VerifyOptions{})
	if !balancedReport.Passed || balancedReport.Summary.StubChecks == nil || balancedReport.Summary.StubChecks.Count != 1 {
		t.Fatalf("expected balanced bool examples to pass: %+v", balancedReport)
	}
}

func TestCore05QuantifiersAndPermutationSMTAndConcrete(t *testing.T) {
	requireZ3(t)

	// 1. Parse-time arity & binder checks for exists, count, permutation.
	for _, badExpr := range []string{
		"permutation(result)",
		"permutation(result, xs, xs)",
		"exists(i, 0, len(xs))",
		"count(i, 0, len(xs))",
		"exists(result, 0, len(xs), true)",
		"count(true, 0, len(xs), true)",
	} {
		spec := "# prim\n## Behavior\n### `Keep(xs: bytes) -> bytes`\n- Returns `" + badExpr + "`\n"
		if storeypole.ParseCore(strings.NewReader(spec)).Passed {
			t.Fatalf("ParseCore accepted invalid primitive %q", badExpr)
		}
		if storeypole.Parse(strings.NewReader(spec)).Passed {
			t.Fatalf("Parse accepted invalid primitive %q", badExpr)
		}
	}

	// 2. SMT proof & falsification for exists + count on fixed-length byte sequence.
	hasZeroCode := `func HasZero2(xs []byte) bool {
	if len(xs) != 2 {
		return false
	}
	return xs[0] == 0 || xs[1] == 0
}`
	hasZeroSpec := "# haszero\n## Permissions\n- Only: `pure`\n## Behavior\n" +
		"### `HasZero2(xs: bytes) -> bool`\n" +
		"- Given `len(xs) == 2`\n" +
		"- Returns `result == exists(i, 0, len(xs), load_u8(xs, i) == 0)`\n" +
		"- Returns `(count(i, 0, len(xs), load_u8(xs, i) == 0) > 0) == result`\n" +
		"| xs | returns |\n| --- | --- |\n| b\"\\0a\" | true |\n| b\"ab\" | false |\n" +
		"#### Fuzz (6 runs, `xs`: bytes(2..=2))\n" +
		"- `HasZero2(xs) == exists(i, 0, len(xs), load_u8(xs, i) == 0)`\n" +
		"- `(count(i, 0, len(xs), load_u8(xs, i) == 0) > 0) == HasZero2(xs)`\n"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, hasZeroSpec, hasZeroCode)}, storeypole.VerifyOptions{})
	if !report.Passed {
		t.Fatalf("exists/count proof and fuzz failed: %+v", report)
	}

	// Broken implementation (misses xs[1]) must fail at proof.
	brokenZeroCode := `func HasZero2(xs []byte) bool {
	if len(xs) != 2 {
		return false
	}
	return xs[0] == 0
}`
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, hasZeroSpec, brokenZeroCode)}, storeypole.VerifyOptions{}), "proof")

	// 3. SMT proof & falsification + concrete evaluation for permutation(result, xs).
	permSpec := "# perm\n## Permissions\n- Only: `pure`\n## Behavior\n" +
		"### `Identity(xs: bytes) -> bytes`\n" +
		"- Returns `permutation(result, xs)`\n" +
		"- Returns `len(result) == len(xs)`\n" +
		"| xs | returns |\n| --- | --- |\n| b\"ab\" | b\"ab\" |\n" +
		"#### Fuzz (4 runs, `xs`: bytes(0..=8))\n" +
		"- `permutation(Identity(xs), xs)`\n" +
		"#### Simulate (2 seeds, seed_start: 1)\n" +
		"- `permutation(b\"ab\", b\"ba\") and not permutation(b\"aa\", b\"ab\")`\n"
	permReport := storeypole.Verify(t.Context(), []string{samplePackage(t, permSpec, "func Identity(xs []byte) []byte { return xs }")}, storeypole.VerifyOptions{})
	if !permReport.Passed {
		t.Fatalf("permutation proof and concrete checks failed: %+v", permReport)
	}

	// Returning nil/empty bytes falsifies permutation(result, xs) at proof.
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, permSpec, "func Identity(xs []byte) []byte { return nil }")}, storeypole.VerifyOptions{}), "proof")
}

func TestCore05VacuityRejectsTrivialStubsAcrossReturnTypes(t *testing.T) {
	requireZ3(t)
	cases := []struct {
		name   string
		spec   string
		code   string
		actual any
	}{
		{
			name:   "bool tautology",
			spec:   "# vac\n## Behavior\n### `Check(x: i64) -> bool`\n- Returns `result == true or result == false`\n",
			code:   "func Check(x int64) bool { return x > 0 }",
			actual: true,
		},
		{
			name:   "bool one-sided true",
			spec:   "# vac\n## Behavior\n### `Check(x: i64) -> bool`\n- Given `x > 0`\n- Returns `result == true`\n",
			code:   "func Check(x int64) bool { return x > 0 }",
			actual: true,
		},
		{
			name:   "i64 zero survives",
			spec:   "# vac\n## Behavior\n### `NonNeg(x: i64) -> i64`\n- Given `x >= 0`\n- Returns `result >= 0`\n",
			code:   "func NonNeg(x int64) int64 { return x }",
			actual: int64(0),
		},
		{
			name:   "i32 zero survives",
			spec:   "# vac\n## Behavior\n### `NonNeg(x: i32) -> i32`\n- Given `x >= 0`\n- Returns `result >= 0`\n",
			code:   "func NonNeg(x int32) int32 { return x }",
			actual: int64(0),
		},
		{
			name:   "string empty survives",
			spec:   "# vac\n## Behavior\n### `Echo(s: string) -> string`\n- Returns `len(result) >= 0`\n",
			code:   "func Echo(s string) string { return s }",
			actual: "",
		},
		{
			name:   "bytes empty survives",
			spec:   "# vac\n## Behavior\n### `Echo(b: bytes) -> bytes`\n- Returns `len(result) >= 0`\n",
			code:   "func Echo(b []byte) []byte { return b }",
			actual: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report := storeypole.Verify(t.Context(), []string{samplePackage(t, tc.spec, tc.code)}, storeypole.VerifyOptions{})
			d := rejected(t, report, "vacuity")
			if d.Witness == nil || d.Witness.Kind != "vacuity" || d.Witness.Actual != tc.actual {
				t.Fatalf("expected vacuity witness with actual=%#v, got %+v", tc.actual, d.Witness)
			}
		})
	}

	// Expect Failure with Stage: vacuity passes on vacuous contract and fails on strong contract.
	expectVacuous := "# vac\n## Behavior\n### `Check(x: i64) -> bool`\n- Returns `result == true or result == false`\n## Expect Failure\n- Stage: `vacuity`\n"
	passNeg := storeypole.Verify(t.Context(), []string{samplePackage(t, expectVacuous, "func Check(x int64) bool { return x > 0 }")}, storeypole.VerifyOptions{})
	if !passNeg.Passed {
		t.Fatalf("expected Expect Failure vacuity to pass: %+v", passNeg)
	}
	expectStrong := "# vac\n## Behavior\n### `Check(x: i64) -> bool`\n- Returns `result == (x > 0)`\n## Expect Failure\n- Stage: `vacuity`\n"
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, expectStrong, "func Check(x int64) bool { return x > 0 }")}, storeypole.VerifyOptions{}), "vacuity")
}

func TestCore05FederationBackwardCompatibility(t *testing.T) {
	requireZ3(t)
	consumer := "# consumer\n## Permissions\n- Only: `pure`\n## Imports\n- `pricing.rs.v.md`\n## Behavior\n" +
		"### `Value(x: i64) -> i64`\n- Returns `result == x`\n"
	const foreign = "# pricing\n## Permissions\n- Only: `pure`\n## Behavior\n### `price() -> i64`\n- Returns `result == 1`\n"
	const foreignSrc = "pub fn price() -> i64 { 1 }\n"
	specHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreign)))
	srcHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreignSrc)))

	for _, tc := range []struct {
		name    string
		schema  string
		core    string
		profile string
	}{
		{"v0.3 receipt", "verifiedmark-report/0.3", "verifiedmark-core/0.3", "verifiedmark-rust/0.3"},
		{"v0.4 receipt", "verifiedmark-report/0.4", "verifiedmark-core/0.4", "verifiedmark-rust/0.4"},
		{"v0.5 receipt", "verifiedmark-report/0.5", "verifiedmark-core/0.5", "verifiedmark-rust/0.5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := samplePackage(t, consumer, "func Value(x int64) int64 { return x }")
			writeDependencySpec(t, dir, "pricing.rs.v.md", foreign)
			writeDependencySpec(t, dir, "pricing.rs", foreignSrc)
			receipt := fmt.Sprintf(
				`{"schema_version":%q,"profile":%q,"passed":true,"stage":"ok","diagnostics":[],"evidence":[{"spec":"pricing.rs.v.md","spec_digest":%q,"core":%q,"profile":%q,"effective_policy":{"permissions":{"mode":"only","capabilities":["pure"]},"overflow":"checked"},"checked_inputs":{"pricing.rs":%q},"eligible":true}]}`,
				tc.schema, tc.profile, specHash, tc.core, tc.profile, srcHash,
			)
			writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", receipt)
			report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{})
			if !report.Passed {
				t.Fatalf("expected %s to be accepted: %+v", tc.name, report)
			}
		})
	}
}
