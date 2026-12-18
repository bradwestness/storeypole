package storeypole_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestGoStringContractsUseByteLength(t *testing.T) {
	requireZ3(t)
	spec := "# text\n## Behavior\n### `Value(s: string) -> i64`\n- Returns `result == len(s)`\n" +
		"| s | returns |\n| --- | --- |\n| \"\" | 0 |\n| 'é💡' | 6 |\n| \"\\xff\" | 1 |\n"
	code := "func Value(s string) int64 { return int64(len(s)) }"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 3 {
		t.Fatalf("expected Go byte lengths, got %+v", report)
	}
}

func TestGoStringPredicateCounterexample(t *testing.T) {
	requireZ3(t)
	spec := "# text\n## Behavior\n### `Value(s: string) -> bool`\n" +
		"- Returns `result == starts_with(s, 'é')`\n"
	code := "import \"strings\"; func Value(s string) bool { return strings.HasPrefix(s, \"é\") }"
	options := storeypole.VerifyOptions{}
	if report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, options); !report.Passed {
		t.Fatalf("prefix contract failed: %+v", report)
	}
	wrong := strings.Replace(spec, "starts_with", "ends_with", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, wrong, code)}, options), "proof")
	if d.Witness == nil {
		t.Fatal("missing string counterexample")
	}
	input, ok := d.Witness.Inputs["s"].(string)
	if encoded, binary := d.Witness.Inputs["s"].(map[string]string); binary {
		value, err := base64.StdEncoding.DecodeString(encoded["base64"])
		input, ok = string(value), err == nil
	}
	if !ok || strings.HasPrefix(input, "é") == strings.HasSuffix(input, "é") {
		t.Fatalf("invalid string counterexample: %+v", d.Witness)
	}
}
