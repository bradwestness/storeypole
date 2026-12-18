package storeypole

import (
	"strings"
	"testing"
)

func TestCoreRejectsMalformedExpressions(t *testing.T) {
	tests := []string{"x +", "x == 1 == true", "x implies", "if true then x", "x between 1 or 2", "x .", "len(x,)", "x @ 3", `x == "\q"`}
	for _, expr := range tests {
		t.Run(expr, func(t *testing.T) {
			doc := "# test\n\n## Behavior\n### `f(x: int) -> bool`\n- Returns `" + expr + "`\n"
			report := ParseCore(strings.NewReader(doc))
			if report.Passed || report.Diagnostics[0].Line != 5 {
				t.Fatalf("expected a clause diagnostic on line 5, got %+v", report)
			}
		})
	}
}
