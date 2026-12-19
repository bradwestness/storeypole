package storeypole

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"

	"github.com/bradwestness/storeypole/internal/syntax"
	"golang.org/x/tools/go/ssa"
)

type modeledPanic struct {
	path    string
	fault   string
	isConst bool
	pos     token.Pos
}

type modeledFaultError struct {
	fault string
}

func (e modeledFaultError) Error() string {
	return fmt.Sprintf("modeled failure %q", e.fault)
}

func isModeledPanicInterface(node *ssa.MakeInterface) bool {
	iface, ok := node.Type().Underlying().(*types.Interface)
	if !ok || iface.NumMethods() != 0 || !matches(node.X.Type(), "string") {
		return false
	}
	refs := node.Referrers()
	if refs == nil || len(*refs) == 0 {
		return false
	}
	for _, ref := range *refs {
		if _, isPanic := ref.(*ssa.Panic); !isPanic {
			return false
		}
	}
	return true
}

func isModeledPanic(node *ssa.Panic) bool {
	mi, ok := node.X.(*ssa.MakeInterface)
	return ok && isModeledPanicInterface(mi)
}

func panicLiteral(node *ssa.Panic) (string, bool) {
	mi, ok := node.X.(*ssa.MakeInterface)
	if !ok {
		return "", false
	}
	c, ok := mi.X.(*ssa.Const)
	if !ok || c.Value == nil || c.Value.Kind() != constant.String {
		return "", false
	}
	text := constant.StringVal(c.Value)
	return text, text != ""
}

func concretePanic(frame concreteFrame, parent *ssa.Function, node *ssa.Panic) error {
	if !isModeledPanic(node) {
		return fmt.Errorf("unsupported panic payload in %s", parent)
	}
	val, err := frame.value(node.X)
	if err != nil {
		return err
	}
	text, ok := val.data.(string)
	if !ok || text == "" {
		return fmt.Errorf("panic must supply a non-empty string fault in %s", parent)
	}
	return modeledFaultError{fault: text}
}

func specExpectedFaults(file specFile) map[string]map[string]bool {
	byFn := make(map[string]map[string]bool)
	for _, fn := range file.spec.functions {
		for _, suite := range fn.workloads.scenarios {
			collectScenarioFaults(suite, byFn)
		}
	}
	return byFn
}

func collectScenarioFaults(suite syntax.Scenario, byFn map[string]map[string]bool) {
	var lastCall string
	for _, step := range suite.Steps {
		if step.Kind == "When" && !syntax.IsClockAdvance(step.Expression) {
			if node, err := syntax.ParseExpr(step.Expression); err == nil && node.Op == "call" {
				lastCall = node.Text
			}
		} else if step.Kind == "Then" && lastCall != "" {
			if fault, ok := syntax.MatchFailsWith(step.Expression); ok {
				if byFn[lastCall] == nil {
					byFn[lastCall] = make(map[string]bool)
				}
				byFn[lastCall][fault] = true
			}
		}
	}
}

func hasPostconditions(contracts []contract) bool {
	for _, c := range contracts {
		if !c.given {
			return true
		}
	}
	return false
}
