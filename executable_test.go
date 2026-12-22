package storeypole_test

import (
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestExecutableScenarios(t *testing.T) {
	requireZ3(t)
	spec := "# executable\n## Behavior\n### `Value(s: string) -> string`\n- Returns `result == s`\n" +
		"#### Scenario: multiple calls\n- Given `seed = 17`\n- When `Value('alpha')`\n" +
		"- Then `returns contains 'pha'`\n- Then `stdout == ''`\n" +
		"- When `Value('beta')`\n- Then `returns == 'beta'`\n"
	options := storeypole.VerifyOptions{}
	code := "func Value(s string) string { return s }"
	if got := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, options); !got.Passed {
		t.Fatalf("scenario failed: %+v", got)
	}
	bad := strings.Replace(spec, "returns == 'beta'", "returns == 'alpha'", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, bad, code)}, options), "scenario")
	if d.Witness == nil || d.Witness.Seed == nil || *d.Witness.Seed != 17 || d.Witness.Actual != "beta" || d.Witness.Inputs["s"] != "beta" {
		t.Fatalf("expected replayable scenario witness, got %+v", d.Witness)
	}
}

func TestExecutableFuzzCoversEndpoints(t *testing.T) {
	requireZ3(t)
	spec := "# executable\n## Constants\n- `MAX = 7`\n## Behavior\n### `Value(x: i64) -> i64`\n" +
		"- Returns `result == x`\n" +
		"#### Fuzz (4 runs, `x`: int(-2..=MAX))\n- `Value(x) < 8`\n"
	options := storeypole.VerifyOptions{}
	code := "func Value(x int64) int64 { return x }"
	if got := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, options); !got.Passed || got.Summary.FuzzRuns != 4 {
		t.Fatalf("expected four fuzz runs: %+v", got)
	}
	bad := strings.Replace(spec, "Value(x) < 8", "Value(x) < 7", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, bad, code)}, options), "scenario")
	if d.Witness == nil || d.Witness.Seed == nil || d.Witness.Inputs["x"] != int64(7) {
		t.Fatalf("upper endpoint must produce a replayable failure: %+v", d.Witness)
	}
}

func TestExecutableSimulation(t *testing.T) {
	requireZ3(t)
	spec := "# executable\n## Behavior\n### `Value(x: i64) -> i64`\n- Returns `result == x`\n" +
		"#### Simulate (3 seeds, seed_start: 42)\n- `Value(13) == 13`\n"
	options := storeypole.VerifyOptions{}
	code := "func Value(x int64) int64 { return x }"
	if got := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, options); !got.Passed || got.Summary.Simulations != 3 {
		t.Fatalf("expected three seeds: %+v", got)
	}
	bad := strings.Replace(spec, "Value(13) == 13", "Value(13) == 14", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, bad, code)}, options), "simulate")
	if d.Witness == nil || d.Witness.Seed == nil || *d.Witness.Seed != 42 {
		t.Fatalf("missing replay seed: %+v", d.Witness)
	}
}

func TestVirtualClockAdvancesAndResets(t *testing.T) {
	requireZ3(t)
	spec := "# clock\n## Permissions\n- Only: `clock`\n## Behavior\n### `Value() -> i64`\n" +
		"#### Scenario: time passes\n- Given `clock = '2026-01-01T00:00:00Z'`\n" +
		"- When `Value()`\n- Then `returns == 1767225600`\n- When `advance_clock(2s)`\n" +
		"- When `Value()`\n- Then `returns == 1767225602`\n" +
		"#### Scenario: independent state\n- When `Value()`\n- Then `returns == 0`\n" +
		"#### Simulate (2 seeds)\n- Given `clock = '2026-01-01T00:00:00Z'`\n- `Value() == 1767225600`\n"
	source := "import \"time\"; func Value() int64 { return time.Now().Unix() }"
	options := storeypole.VerifyOptions{}
	got := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, options)
	if !got.Passed || got.Summary.Simulations != 2 || got.Summary.Examples != 2 {
		t.Fatalf("virtual clock verification failed: %+v", got)
	}
	withoutPermission := strings.Replace(spec, "Only: `clock`", "Only: `pure`", 1)
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, withoutPermission, source)}, options), "capabilities")
}

func TestVirtualRNGIsBoundedAndReplays(t *testing.T) {
	requireZ3(t)
	spec := "# rng\n## Permissions\n- Only: `rng`\n## Behavior\n### `Value(n: i64) -> i64`\n" +
		"- Given `n > 0`\n- Returns `1 <= result <= n`\n" +
		"#### Simulate (4 seeds, seed_start: 155)\n- `1 <= Value(8) <= 8`\n"
	source := "import \"math/rand/v2\"; func Value(n int64) int64 { return 1 + rand.Int64N(n) }"
	options := storeypole.VerifyOptions{}
	got := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, options)
	if !got.Passed || got.Summary.Simulations != 4 {
		t.Fatalf("seeded RNG verification failed: %+v", got)
	}
	unsafe := strings.Replace(spec, "- Given `n > 0`\n", "", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, unsafe, source)}, options), "proof")
	if !strings.Contains(d.Message, "positive random bound") {
		t.Fatalf("expected proof of RNG precondition, got %+v", d)
	}
}

func TestMermaidSequencesExecuteCalls(t *testing.T) {
	requireZ3(t)
	spec := identitySpec +
		"\n#### Sequence: nested\n- Seed: 9\n~~~mermaid\nsequenceDiagram\n" +
		"Client->>Module: Value(12)\nModule-->>Client: 12\nNote over Client: stdout \"\"\n~~~\n" +
		"## Sequence: module\n~~~mermaid\nsequenceDiagram\nClient->>Module: Value(4)\nModule-->>Client: any\n~~~\n"
	options := storeypole.VerifyOptions{}
	code := "func Value(x int64) int64 { return x }"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, options)
	if !report.Passed || report.Summary.Examples != 3 {
		t.Fatalf("sequences failed: %+v", report)
	}
	bad := strings.Replace(spec, "Module-->>Client: 12", "Module-->>Client: 13", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, bad, code)}, options), "scenario")
	if d.Witness == nil || d.Witness.Seed == nil || *d.Witness.Seed != 9 || d.Witness.Actual != int64(12) {
		t.Fatalf("expected sequence replay witness: %+v", d)
	}
}
