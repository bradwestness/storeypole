package storeypole_test

import (
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestIEEEFloatContractsAndNaNWitness(t *testing.T) {
	requireZ3(t)
	spec := "# floating\n## Behavior\n### `Value(x: f64) -> f64`\n- Given `x == x`\n" +
		"- Returns `result == x * 2.0`\n| x | returns |\n| --- | --- |\n| 0.25 | 0.5 |\n" +
		"#### Scenario: negative fractional\n- When `Value(-0.25)`\n- Then `returns == -0.5`\n"
	source := "func Value(x float64) float64 { return x * 2 }"
	options := storeypole.VerifyOptions{}
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, options)
	if !report.Passed {
		t.Fatalf("floating-point verification failed: %+v", report)
	}
	bad := strings.Replace(spec, "- Given `x == x`\n", "", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, bad, source)}, options), "proof")
	if d.Witness == nil || d.Witness.Inputs["x"] != "NaN" {
		t.Fatalf("expected IEEE-754 NaN witness, got %+v", d.Witness)
	}
}
