package storeypole

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type sequenceKey struct {
	spec string
	line int
}

type sequenceAction struct {
	line       int
	kind       string
	receiver   string
	expression string
}

type sequenceSuite struct {
	ast          map[string]any
	line         int
	seed         uint64
	participants []syntax.SequenceParticipant
	actions      []sequenceAction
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
			participants, err := syntax.ParseSequenceParticipants(line.Body, line.Number)
			if err != nil {
				return suite, err
			}
			actions, err := sequenceActions(line)
			suite.participants = participants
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
	if len(actions) == 0 {
		return nil, fence.Errorf("sequence requires at least one call")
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
		node, err := syntax.ParseExpr(expression)
		if err != nil || node.Op != "call" {
			return sequenceAction{}, nil, line.Errorf("invalid sequence invocation %q", expression)
		}
		return sequenceAction{line: line.Number, kind: "call", receiver: edge[3], expression: expression}, &sequenceRoute{edge[1], edge[3]}, nil
	}
	if pending == nil || pending.from != edge[3] || pending.to != edge[1] {
		return sequenceAction{}, nil, line.Errorf("return direction must reverse the preceding call")
	}
	if _, err := syntax.ParseExpr(expression); err != nil {
		return sequenceAction{}, nil, line.Errorf("invalid sequence return %q", expression)
	}
	return sequenceAction{line: line.Number, kind: "return", expression: expression}, nil, nil
}

func (w *dependencyWorkspace) resolveSequences(file specFile) *Diagnostic {
	for _, suite := range file.spec.sequences {
		if d := w.resolveSequenceSuite(file, suite); d != nil {
			return d
		}
	}
	for _, fn := range file.spec.functions {
		for _, suite := range fn.workloads.sequences {
			if d := w.resolveSequenceSuite(file, suite); d != nil {
				return d
			}
		}
	}
	return nil
}

func (w *dependencyWorkspace) resolveSequenceSuite(file specFile, suite sequenceSuite) *Diagnostic {
	resolved := make(map[string]string)
	for _, p := range suite.participants {
		if !p.HasTarget {
			continue
		}
		targetPath, d := w.resolveSequenceTarget(file, p)
		if d != nil {
			return d
		}
		resolved[p.Alias] = targetPath
	}
	receivers := make(map[string]int)
	for _, action := range suite.actions {
		if action.kind == "call" {
			if _, seen := receivers[action.receiver]; !seen {
				receivers[action.receiver] = action.line
			}
		}
	}
	for recv, line := range receivers {
		if resolved[recv] != "" {
			continue
		}
		if len(receivers) > 1 {
			return dependencyDiagnostic(file.path, line, fmt.Sprintf("multi-receiver sequence must bind receiver %q with 'participant %s as <module>'", recv, recv))
		}
		resolved[recv] = file.path
	}
	w.sequenceTargets[sequenceKey{spec: file.path, line: suite.line}] = resolved
	return nil
}

func (w *dependencyWorkspace) resolveSequenceTarget(file specFile, p syntax.SequenceParticipant) (string, *Diagnostic) {
	if p.Target == file.spec.name {
		if file.spec.kind != "behavior" {
			return "", dependencyDiagnostic(file.path, p.Line, fmt.Sprintf("sequence participant %q targets non-behavior module %q", p.Alias, p.Target))
		}
		return file.path, nil
	}
	root := dependencyRoot(filepath.Dir(file.path))
	index, err := w.catalog(root)
	if err != nil {
		return "", dependencyDiagnostic(file.path, p.Line, err.Error())
	}
	paths := index[p.Target]
	if len(paths) == 0 {
		return "", dependencyDiagnostic(file.path, p.Line, fmt.Sprintf("sequence participant %q targets missing module %q", p.Alias, p.Target))
	}
	if len(paths) > 1 {
		return "", dependencyDiagnostic(file.path, p.Line, fmt.Sprintf("sequence participant %q targets ambiguous module %q (%d matches)", p.Alias, p.Target, len(paths)))
	}
	target, d := w.load(paths[0])
	if d != nil {
		return "", d
	}
	if target.spec.kind != "behavior" {
		return "", dependencyDiagnostic(file.path, p.Line, fmt.Sprintf("sequence participant %q targets %s module %q, expected behavior", p.Alias, target.spec.kind, p.Target))
	}
	if target.spec.expectFailure != nil {
		return "", dependencyDiagnostic(file.path, p.Line, fmt.Sprintf("sequence participant %q cannot target negative specimen %q", p.Alias, p.Target))
	}
	if d := w.selectPath(target.path); d != nil {
		return "", d
	}
	return target.path, nil
}

func (v executableVerifier) sequence(e entry, suite sequenceSuite, names map[string]concreteValue) *Diagnostic {
	scope := v.scope(e, newVirtualHost(suite.seed), names)
	targets := v.sequenceTargets[sequenceKey{spec: e.spec, line: suite.line}]
	var current invocation
	for _, action := range suite.actions {
		got, want, err := v.sequenceStep(e, scope, targets, &current, action)
		if err != nil {
			return executableFailure(e, "scenario", "scenario", action.line, suite.seed, current.inputs, want, got,
				fmt.Sprintf("sequence %q: %v", suite.ast["label"], err))
		}
	}
	return nil
}

func (v executableVerifier) sequenceStep(e entry, scope concreteScope, targets map[string]string, current *invocation, action sequenceAction) (any, any, error) {
	switch action.kind {
	case "call":
		targetSpec := targets[action.receiver]
		if targetSpec == "" {
			targetSpec = e.spec
		}
		entries := v.bySpec[targetSpec]
		if entries == nil {
			entries = v.entries
		}
		call, err := scope.scenarioCallIn(action.expression, entries)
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
