package storeypole

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/budget"
	"github.com/bradwestness/storeypole/internal/syntax"
)

const unboundedOverflow overflowMode = "unbounded"

func (d *document) readGoLimits(policy *goPolicy) error {
	seen := make(map[string]bool)
	if !strings.HasPrefix(d.peek(), "- ") {
		return d.errorf("expected a limits directive")
	}
	for strings.HasPrefix(d.peek(), "- ") {
		item := syntax.Line{Text: d.peek(), Number: d.next + 1}
		key, text, ok := syntax.Directive(item)
		if !ok || seen[key] {
			return d.errorf("invalid or duplicate limits directive %q", d.peek())
		}
		seen[key] = true
		if err := policy.limit(item, key, text); err != nil {
			return err
		}
		d.next++
		d.skipBlank()
	}
	return nil
}

func (p *goPolicy) limit(line syntax.Line, key, text string) error {
	switch key {
	case "overflow":
		mode := overflowMode(text)
		switch mode {
		case checkedOverflow, bitVectorOverflow, unboundedOverflow:
			p.overflow, p.limitsLine = mode, line.Number
			return nil
		}
	case "instructions":
		count, err := strconv.Atoi(text)
		if err == nil && count > 0 {
			p.instructions, p.instructionsLine = count, line.Number
			return nil
		}
		return line.Errorf("Instructions requires a positive integer upper bound")
	}
	return line.Errorf("unsupported Go limits directive %q", line.Text)
}

func narrowerInstructions(child, parent int) bool {
	return budget.Narrows(int64(child), int64(parent))
}

type proofBudget struct {
	entry
	instructions int
}

func (b proofBudget) check() *Diagnostic {
	e := b.entry
	if e.maxInstructions != 0 && b.instructions > e.maxInstructions {
		d := e.diagnostic("budget", e.line, fmt.Sprintf("SSA instruction upper bound %d exceeds the declared budget %d", b.instructions, e.maxInstructions))
		return &d
	}
	return nil
}
