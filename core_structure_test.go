package storeypole

import (
	"io"
	"strings"
	"testing"
)

func TestCoreRejectsInvalidExecutableDeclarations(t *testing.T) {
	behavior := "# demo\n## Behavior\n### `run(x: int) -> int`\n"
	for _, tc := range []struct {
		name string
		doc  string
		line int
	}{
		{"wrong table columns", behavior + "| other | returns |\n| --- | --- |\n| 1 | 1 |\n", 4},
		{"duplicate table column", behavior + "| x | x | returns |\n| --- | --- | --- |\n| 1 | 1 | 1 |\n", 4},
		{"assertion before invocation", behavior + "#### Scenario: order\n- Then `returns == 1`\n", 5},
		{"bad HTTP post-state", behavior + "#### Scenario: order\n- When `run(1)`\n- Then `http POST \"https://example.test\" was called with bad`\n", 6},
		{"reversed fuzz range", behavior + "#### Fuzz (2 runs, `x`: int(3..=1))\n- `true`\n", 4},
		{"simulation crosses signed seed bound", behavior + "#### Simulate (2 seeds, seed_start: 9223372036854775807)\n- `true`\n", 4},
		{"malformed pre-state", behavior + "#### Simulate (2 seeds)\n- Given `clock = \"tomorrow\"`\n- `true`\n", 5},
		{"nonzero-arity test", "# test\n## Tests\n### `run(x: int) -> bool`\n", 3},
		{"wrong diagram type", behavior + "## Sequence: invalid\n~~~mermaid\nstateDiagram-v2\n~~~\n", 5},
		{"unknown labeled section", "# demo\n## Behavior: label\n### `run() -> unit`\n", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := ParseCore(strings.NewReader(tc.doc))
			if report.Passed || len(report.Diagnostics) != 1 || report.Diagnostics[0].Line != tc.line {
				t.Fatalf("expected a parse diagnostic on line %d, got %+v", tc.line, report)
			}
		})
	}
}

func TestCoreNestedSequenceAndDefaultSimulationSeed(t *testing.T) {
	input := "# demo\n## Behavior\n### `run() -> unit`\n" +
		"#### Sequence: once\n- Seed: 42\n~~~mermaid\nsequenceDiagram\nA->>B: run()\nB-->>A: unit\n~~~\n" +
		"#### Simulate (2 seeds)\n- `true`\n"
	report := ParseCore(strings.NewReader(input))
	if !report.Passed || len(report.Spec.Sequences) != 1 {
		t.Fatalf("unexpected AST: %+v", report)
	}
	sequence := report.Spec.Sequences[0].(map[string]any)
	simulation := report.Spec.Functions[0].Simulate[0].(map[string]any)
	if sequence["label"] != "once" || sequence["seed"] != uint64(42) || simulation["seed_start"] != uint64(1) {
		t.Fatalf("unexpected declarations: %+v, %+v", sequence, simulation)
	}
}

func TestParseCapturesFunctionDocumentation(t *testing.T) {
	spec := "# demo\nModule description.\n## Behavior\n### `Echo(input: string) -> string`\n" +
		"Returns the input verbatim.\n- Param `input`: Bytes supplied by the caller.\n- Returns `result == input`\n"
	for _, parser := range []func(io.Reader) ASTReport{ParseCore, Parse} {
		report := parser(strings.NewReader(spec))
		if !report.Passed {
			t.Fatalf("unexpected parse failure: %+v", report)
		}
		fn := report.Spec.Functions[0]
		if report.Spec.Description != "Module description." || fn.Description != "Returns the input verbatim." ||
			fn.ParameterDocs["input"] != "Bytes supplied by the caller." {
			t.Fatalf("missing docstrings in %+v", fn)
		}
	}
}
