package storeypole

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
	"golang.org/x/tools/go/ssa"
)

type executableVerifier struct {
	ctx     context.Context
	entries map[string]entry
	active  map[*ssa.Function]entry
	links   goLinks
}

func executableEntries(entries []entry) map[string]entry {
	result := make(map[string]entry, len(entries))
	for _, target := range entries {
		result[target.name] = target
	}
	return result
}

func (v executableVerifier) scope(e entry, host *virtualHost, bindings map[string]concreteValue) concreteScope {
	run := newConcreteRun(v.ctx, host)
	run.entries, run.links = v.active, v.links
	return concreteScope{run: run, records: e.records, entries: v.entries, names: bindings, overflow: e.overflow}
}

func (v executableVerifier) scenario(e entry, suite syntax.Scenario, names map[string]concreteValue) *Diagnostic {
	host := newVirtualHost(0)
	scope := v.scope(e, host, names)
	var current invocation
	for _, step := range suite.Steps {
		var err error
		switch step.Kind {
		case "Given":
			err = host.setup(step.Expression)
		case "When":
			if syntax.IsClockAdvance(step.Expression) {
				err = host.advance(step.Expression)
			} else {
				current, err = scope.scenarioCall(step.Expression)
			}
		case "Then":
			ok, actual, assertErr := scope.scenarioAssertion(current, step.Expression)
			if !ok && assertErr == nil {
				return executableFailure(e, "scenario", "scenario", step.Line, host.seed, current.inputs, step.Expression, actual,
					fmt.Sprintf("scenario %q failed: %s", suite.Label, step.Expression))
			}
			err = assertErr
		}
		if err != nil {
			return executableFailure(e, "scenario", "scenario", step.Line, host.seed, current.inputs, step.Expression, nil,
				fmt.Sprintf("scenario %q: %v", suite.Label, err))
		}
	}
	return nil
}

func (s concreteScope) scenarioCall(source string) (invocation, error) {
	expr, err := syntax.ParseExpr(source)
	if err != nil {
		return invocation{}, err
	}
	target, known := s.entries[expr.Text]
	if expr.Op != "call" || !known {
		return invocation{}, fmt.Errorf("scenario call must name a specified function, got %q", source)
	}
	args, err := s.arguments(expr.Args)
	if err != nil {
		return invocation{}, err
	}
	return s.run.invoke(target, args)
}

func (s concreteScope) scenarioAssertion(current invocation, expr string) (bool, any, error) {
	if ok, actual, known := s.run.environment.checkState(expr); known {
		return ok, actual, nil
	}
	if current.target == "" {
		return false, nil, fmt.Errorf("assertion requires a previous invocation")
	}
	target, rest, _ := strings.Cut(expr, " ")
	operator, operand, _ := strings.Cut(strings.TrimSpace(rest), " ")
	actual := invocationValue(current)
	if target == "stdout" {
		actual = concreteValue{data: current.stdout}
	}
	if operator == "contains" {
		switch value := actual.data.(type) {
		case string:
			return strings.Contains(value, scenarioText(operand)), actual.report(), nil
		case []byte:
			return strings.Contains(string(value), scenarioText(operand)), actual.report(), nil
		default:
			return false, actual.report(), fmt.Errorf("contains requires a string or bytes result")
		}
	}
	want, err := syntax.ParseExpr(operand)
	if err != nil {
		return false, actual.report(), err
	}
	expected, err := s.value(want)
	if err != nil {
		return false, actual.report(), err
	}
	return concreteEqual(expected, actual), actual.report(), nil
}

func executableFailure(e entry, stage, kind string, line int, seed uint64, inputs map[string]any, expected, actual any, message string) *Diagnostic {
	if inputs == nil {
		inputs = make(map[string]any)
	}
	d := e.diagnostic(stage, line, message)
	d.Witness = &Witness{Kind: kind, Seed: &seed, Inputs: inputs, Expect: expected, Actual: actual}
	return &d
}

func (v executableVerifier) simulation(e entry, suite syntax.Simulation, names map[string]concreteValue, report *Report) *Diagnostic {
	properties, err := executableProperties(suite.Properties)
	if err != nil {
		return executableFailure(e, "simulate", "simulate", suite.Line, suite.Start, nil, nil, nil, err.Error())
	}
	for offset := range suite.Seeds {
		seed := suite.Start + uint64(offset)
		run, diagnostic := v.simulateSeed(e, suite, properties, names, seed)
		if diagnostic != nil {
			return diagnostic
		}
		if offset == 0 {
			replay, diagnostic := v.simulateSeed(e, suite, properties, names, seed)
			if diagnostic != nil {
				return diagnostic
			}
			if !sameExecution(run, replay) {
				return executableFailure(e, "simulate", "simulate", suite.Line, seed, nil, nil, nil, "first simulation seed produced a different replay")
			}
		}
		report.Summary.Simulations++
	}
	return nil
}

func (v executableVerifier) simulateSeed(e entry, suite syntax.Simulation, properties []*syntax.Expr, names map[string]concreteValue, seed uint64) (*concreteRun, *Diagnostic) {
	host := newVirtualHost(seed)
	scope := v.scope(e, host, names)
	for _, prestate := range suite.Given {
		if err := host.setup(prestate); err != nil {
			return nil, executableFailure(e, "simulate", "simulate", suite.Line, seed, nil, prestate, nil, err.Error())
		}
	}
	source, err := scope.checkProperties(properties, suite.Properties)
	if err != nil {
		inputs, actual := scope.lastInvocation()
		return nil, executableFailure(e, "simulate", "simulate", suite.Line, seed, inputs, source, actual, err.Error())
	}
	return scope.run, nil
}

func sameExecution(first, replay *concreteRun) bool {
	if first.steps != replay.steps ||
		first.environment.stdout.String() != replay.environment.stdout.String() ||
		len(first.calls) != len(replay.calls) {
		return false
	}
	for i, a := range first.calls {
		b := replay.calls[i]
		if a.target != b.target || a.stdout != b.stdout || !reflect.DeepEqual(a.inputs, b.inputs) ||
			!sameOutputs(a.output, b.output) {
			return false
		}
	}
	return true
}

func sameOutputs(a, b []concreteValue) bool {
	if len(a) != len(b) {
		return false
	}
	for i, value := range a {
		if !sameReturn(value, b[i]) {
			return false
		}
	}
	return true
}

func sameReturn(a, b concreteValue) bool {
	switch value := a.data.(type) {
	case float64:
		other, ok := b.data.(float64)
		return ok && math.Float64bits(value) == math.Float64bits(other)
	case concreteRecord:
		other, ok := b.data.(concreteRecord)
		return ok && value.model == other.model && sameOutputs(value.fields, other.fields)
	default:
		return reflect.DeepEqual(a.data, b.data)
	}
}

func executableProperties(source []string) ([]*syntax.Expr, error) {
	nodes := make([]*syntax.Expr, 0, len(source))
	for _, item := range source {
		expr, err := syntax.ParseExpr(item)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, expr)
	}
	return nodes, nil
}

func (s concreteScope) checkProperties(nodes []*syntax.Expr, source []string) (string, error) {
	for i, node := range nodes {
		if err := s.run.ctx.Err(); err != nil {
			return source[i], err
		}
		passed, err := s.boolean(node)
		if err != nil {
			return source[i], fmt.Errorf("property %q: %w", source[i], err)
		}
		if !passed {
			return source[i], fmt.Errorf("property falsified: %s", source[i])
		}
	}
	return "", nil
}

func (s concreteScope) lastInvocation() (map[string]any, any) {
	if len(s.run.calls) == 0 {
		return nil, nil
	}
	last := s.run.calls[len(s.run.calls)-1]
	return last.inputs, invocationValue(last).report()
}

func (v executableVerifier) runScenarios(entries []entry, report *Report) *Diagnostic {
	for _, e := range entries {
		if e.workloads.empty() {
			continue
		}
		constants, err := executableNames(e)
		if err != nil {
			d := e.diagnostic("scenario", e.line, err.Error())
			return &d
		}
		if d := v.scenariosAndFuzz(e, constants, report); d != nil {
			return d
		}
	}
	return nil
}

func (v executableVerifier) runSimulations(entries []entry, report *Report) *Diagnostic {
	for _, e := range entries {
		if len(e.workloads.simulations) == 0 {
			continue
		}
		constants, err := executableNames(e)
		if err != nil {
			d := e.diagnostic("simulate", e.line, err.Error())
			return &d
		}
		for _, suite := range e.workloads.simulations {
			if d := v.simulation(e, suite, constants, report); d != nil {
				return d
			}
		}
	}
	return nil
}

func (v executableVerifier) scenariosAndFuzz(e entry, constants map[string]concreteValue, report *Report) *Diagnostic {
	for _, suite := range e.workloads.scenarios {
		if d := v.scenario(e, suite, constants); d != nil {
			return d
		}
		report.Summary.Examples++
	}
	for _, suite := range e.workloads.machines {
		if d := v.stateMachine(e, suite, constants); d != nil {
			return d
		}
		report.Summary.StateMachines++
	}
	for _, suite := range e.workloads.sequences {
		if d := v.sequence(e, suite, constants); d != nil {
			return d
		}
		report.Summary.Examples++
	}
	for _, suite := range e.workloads.fuzz {
		if d := v.fuzz(e, suite, constants, report); d != nil {
			return d
		}
	}
	return nil
}
