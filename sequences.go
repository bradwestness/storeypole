package storeypole

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type sequenceAction struct {
	line       int
	kind       string
	expression string
}

type sequenceSuite struct {
	ast     map[string]any
	line    int
	seed    uint64
	actions []sequenceAction
}

var (
	sequenceEdge        = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*(-->>|->>)\s*([A-Za-z_][A-Za-z0-9_]*)\s*:\s*(.+)$`)
	sequenceNote        = regexp.MustCompile(`^Note\s+(?:over|left of|right of)\s+[^:]+:\s*stdout\s+(.+)$`)
	sequenceParticipant = regexp.MustCompile(`^(?:participant|actor)\s+[A-Za-z_][A-Za-z0-9_]*(?:\s+as\s+.+)?$`)
)

func parseSequence(body syntax.Section, name string) (sequenceSuite, error) {
	var model syntax.DocumentAST
	if err := syntax.ReadDiagram(&model, body, "sequence", name); err != nil {
		return sequenceSuite{}, err
	}
	ast := model.Sequences[0].(map[string]any)
	seed, _ := ast["seed"].(uint64)
	suite := sequenceSuite{ast: ast, line: body.Heading.Number, seed: seed}
	for _, line := range body.Lines {
		if line.Fence == "mermaid" {
			actions, err := sequenceActions(line)
			suite.actions = actions
			return suite, err
		}
	}
	return suite, body.Heading.Errorf("sequence requires a Mermaid diagram")
}

type sequenceRoute struct {
	from, to string
}

func sequenceActions(fence syntax.Line) ([]sequenceAction, error) {
	var actions []sequenceAction
	var pending *sequenceRoute
	header := true
	for offset, raw := range strings.Split(fence.Body, "\n") {
		line := syntax.Line{Text: strings.TrimSpace(raw), Number: fence.Number + offset + 1}
		if line.Text == "" || strings.HasPrefix(line.Text, "%%") {
			continue
		}
		if header {
			header = false
			continue
		}
		action, next, err := sequenceInstruction(line, pending)
		if err != nil {
			return nil, err
		}
		pending = next
		if action.kind != "" {
			actions = append(actions, action)
		}
	}
	if pending != nil || len(actions) == 0 {
		return nil, fence.Errorf("sequence requires a return for every call")
	}
	return actions, nil
}

func sequenceInstruction(line syntax.Line, pending *sequenceRoute) (sequenceAction, *sequenceRoute, error) {
	if sequenceParticipant.MatchString(line.Text) {
		return sequenceAction{}, pending, nil
	}
	if note := sequenceNote.FindStringSubmatch(line.Text); note != nil && syntax.IsScenarioBytes(note[1]) {
		return sequenceAction{line: line.Number, kind: "stdout", expression: note[1]}, pending, nil
	}
	if edge := sequenceEdge.FindStringSubmatch(line.Text); edge != nil {
		return sequenceMessage(line, edge, pending)
	}
	return sequenceAction{}, nil, line.Errorf("invalid Mermaid sequence instruction %q", line.Text)
}

func sequenceMessage(line syntax.Line, edge []string, pending *sequenceRoute) (sequenceAction, *sequenceRoute, error) {
	expression := strings.TrimSpace(edge[4])
	if edge[2] == "->>" {
		if pending != nil {
			return sequenceAction{}, nil, line.Errorf("sequence call must follow the preceding return")
		}
		node, err := syntax.ParseExpr(expression)
		if err != nil || node.Op != "call" {
			return sequenceAction{}, nil, line.Errorf("invalid sequence invocation %q", expression)
		}
		return sequenceAction{line: line.Number, kind: "call", expression: expression}, &sequenceRoute{edge[1], edge[3]}, nil
	}
	if pending == nil || pending.from != edge[3] || pending.to != edge[1] {
		return sequenceAction{}, nil, line.Errorf("return direction must reverse the preceding call")
	}
	if _, err := syntax.ParseExpr(expression); err != nil {
		return sequenceAction{}, nil, line.Errorf("invalid sequence return %q", expression)
	}
	return sequenceAction{line: line.Number, kind: "return", expression: expression}, nil, nil
}

func (v executableVerifier) sequence(e entry, suite sequenceSuite, names map[string]concreteValue) *Diagnostic {
	scope := v.scope(e, newVirtualHost(suite.seed), names)
	var current invocation
	for _, action := range suite.actions {
		got, want, err := sequenceStep(scope, &current, action)
		if err != nil {
			return executableFailure(e, "scenario", "scenario", action.line, suite.seed, current.inputs, want, got,
				fmt.Sprintf("sequence %q: %v", suite.ast["label"], err))
		}
	}
	return nil
}

func sequenceStep(scope concreteScope, current *invocation, action sequenceAction) (any, any, error) {
	switch action.kind {
	case "call":
		call, err := scope.scenarioCall(action.expression)
		*current = call
		return nil, action.expression, err
	case "return":
		if action.expression == "any" || action.expression == "_" {
			return nil, nil, nil
		}
		ok, actual, err := scope.scenarioAssertion(*current, "returns == "+action.expression)
		if !ok && err == nil {
			err = fmt.Errorf("return assertion failed")
		}
		return actual, action.expression, err
	default:
		ok, actual, err := scope.scenarioAssertion(*current, "stdout == "+action.expression)
		if !ok && err == nil {
			err = fmt.Errorf("stdout assertion failed")
		}
		return actual, action.expression, err
	}
}
