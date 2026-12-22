package storeypole

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
	"golang.org/x/tools/go/ssa"
)

type executableVerifier struct {
	ctx             context.Context
	entries         map[string]entry
	bySpec          map[string]map[string]entry
	sequenceTargets map[sequenceKey]map[string]string
	active          map[*ssa.Function]entry
	links           goLinks
	stubFn          *ssa.Function
	stubVal         *concreteValue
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
	run.stubFn, run.stubVal = v.stubFn, v.stubVal
	return concreteScope{run: run, records: e.records, entries: v.entries, names: bindings, overflow: e.overflow}
}

func (v executableVerifier) scenario(e entry, suite syntax.Scenario, names map[string]concreteValue) *Diagnostic {
	host := newVirtualHost(0)
	scope := v.scope(e, host, names)
	var current invocation
	for _, step := range suite.Steps {
		if d := runScenarioStep(e, suite.Label, host, scope, &current, step); d != nil {
			return d
		}
	}
	if current.fault != "" && !current.faultSettled {
		return executableFailure(e, "scenario", "scenario", suite.Line, host.seed, current.inputs, nil, current.fault,
			fmt.Sprintf("scenario %q: unhandled modeled failure %q", suite.Label, current.fault))
	}
	return nil
}

func runScenarioStep(e entry, label string, host *virtualHost, scope concreteScope, current *invocation, step syntax.ScenarioStep) *Diagnostic {
	switch step.Kind {
	case "Given":
		if current.fault != "" && !current.faultSettled {
			return scenarioStepError(e, label, step, host.seed, *current, fmt.Errorf("unhandled modeled failure %q", current.fault))
		}
		if err := host.setup(step.Expression); err != nil {
			return scenarioStepError(e, label, step, host.seed, *current, err)
		}
	case "When":
		return runScenarioWhen(e, label, host, scope, current, step)
	case "Then":
		return runScenarioThen(e, label, host, scope, current, step)
	}
	return nil
}

func runScenarioWhen(e entry, label string, host *virtualHost, scope concreteScope, current *invocation, step syntax.ScenarioStep) *Diagnostic {
	if current.fault != "" && !current.faultSettled {
		return scenarioStepError(e, label, step, host.seed, *current, fmt.Errorf("unhandled modeled failure %q", current.fault))
	}
	if syntax.IsClockAdvance(step.Expression) {
		if err := host.advance(step.Expression); err != nil {
			return scenarioStepError(e, label, step, host.seed, *current, err)
		}
		return nil
	}
	next, err := scope.scenarioCall(step.Expression)
	var faultErr modeledFaultError
	if err != nil && errors.As(err, &faultErr) {
		*current = next
		return nil
	}
	if err != nil {
		return scenarioStepError(e, label, step, host.seed, next, err)
	}
	*current = next
	return nil
}

func runScenarioThen(e entry, label string, host *virtualHost, scope concreteScope, current *invocation, step syntax.ScenarioStep) *Diagnostic {
	if wantFault, ok := syntax.MatchFailsWith(step.Expression); ok {
		if current.target == "" {
			return scenarioStepError(e, label, step, host.seed, *current, fmt.Errorf("fails with requires a previous invocation"))
		}
		if current.fault == "" {
			return executableFailure(e, "scenario", "scenario", step.Line, host.seed, current.inputs, wantFault, invocationValue(*current).report(),
				fmt.Sprintf("scenario %q failed: expected modeled failure %q, but invocation returned normally", label, wantFault))
		}
		if current.fault != wantFault {
			return executableFailure(e, "scenario", "scenario", step.Line, host.seed, current.inputs, wantFault, current.fault,
				fmt.Sprintf("scenario %q failed: expected modeled failure %q, got %q", label, wantFault, current.fault))
		}
		current.faultSettled = true
		return nil
	}
	if current.fault != "" && !current.faultSettled {
		return scenarioStepError(e, label, step, host.seed, *current, fmt.Errorf("unhandled modeled failure %q; settle with 'fails with' first", current.fault))
	}
	ok, actual, err := scope.scenarioAssertion(*current, step.Expression)
	if err != nil {
		return scenarioStepError(e, label, step, host.seed, *current, err)
	}
	if !ok {
		return executableFailure(e, "scenario", "scenario", step.Line, host.seed, current.inputs, step.Expression, actual,
			fmt.Sprintf("scenario %q failed: %s", label, step.Expression))
	}
	return nil
}

func scenarioStepError(e entry, label string, step syntax.ScenarioStep, seed uint64, current invocation, err error) *Diagnostic {
	return executableFailure(e, "scenario", "scenario", step.Line, seed, current.inputs, step.Expression, nil,
		fmt.Sprintf("scenario %q: %v", label, err))
}

func (s concreteScope) scenarioCall(source string) (invocation, error) {
	return s.scenarioCallIn(source, s.entries)
}

func (s concreteScope) scenarioCallIn(source string, entries map[string]entry) (invocation, error) {
	expr, err := syntax.ParseExpr(source)
	if err != nil {
		return invocation{}, err
	}
	target, known := entries[expr.Text]
	if expr.Op != "call" || !known {
		return invocation{}, fmt.Errorf("scenario call must name a specified function, got %q", source)
	}
	argScope := s
	if target.records != nil {
		argScope.records = target.records
	}
	args, err := argScope.arguments(expr.Args)
	if err != nil {
		return invocation{}, err
	}
	return s.run.invoke(target, args)
}

func (s concreteScope) scenarioAssertion(current invocation, expr string) (bool, any, error) {
	if fields := syntax.MatchHTTP(expr); fields != nil {
		if count, lastCall, ok := syntax.MatchHTTPCalledCount(fields[3]); ok && lastCall {
			if current.target == "" {
				return false, nil, fmt.Errorf("HTTP last-call count assertion requires a previous function invocation")
			}
			got := current.httpCounts[httpKey{method: fields[1], url: scenarioText(fields[2])}]
			return got == count, got, nil
		}
	}
	if ok, actual, known := s.run.environment.checkState(expr); known {
		return ok, actual, nil
	}
	if current.target == "" {
		return false, nil, fmt.Errorf("assertion requires a previous invocation")
	}
	target, rest, _ := strings.Cut(expr, " ")
	if target == "returns" && current.fault != "" {
		return false, current.fault, fmt.Errorf("invocation failed with %q and has no return value", current.fault)
	}
	operator, operand, _ := strings.Cut(strings.TrimSpace(rest), " ")
	actual := assertionTargetValue(current, target)
	if operator == "contains" {
		return checkContainsAssertion(actual, operand)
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

func assertionTargetValue(current invocation, target string) concreteValue {
	switch target {
	case "stdout":
		return concreteValue{data: current.stdout}
	case "stderr":
		return concreteValue{data: current.stderr}
	default:
		return invocationValue(current)
	}
}

func checkContainsAssertion(actual concreteValue, operand string) (bool, any, error) {
	switch value := actual.data.(type) {
	case string:
		return strings.Contains(value, scenarioText(operand)), actual.report(), nil
	case []byte:
		return strings.Contains(string(value), scenarioText(operand)), actual.report(), nil
	default:
		return false, actual.report(), fmt.Errorf("contains requires a string or bytes result")
	}
}

func executableFailure(e entry, stage, kind string, line int, seed uint64, inputs map[string]any, expected, actual any, message string) *Diagnostic {
	if inputs == nil {
		inputs = make(map[string]any)
	}
	d := e.diagnostic(stage, line, message)
	d.Witness = &Witness{Kind: kind, Seed: &seed, Inputs: inputs, Expect: expected, Actual: actual}
	return &d
}

type compiledSimStep struct {
	name   string
	source string
	expr   *syntax.Expr
	line   int
}

func compileSimulationSteps(suite syntax.Simulation) ([]compiledSimStep, error) {
	steps := suite.Steps
	if len(steps) == 0 {
		steps = make([]syntax.SimulationStep, 0, len(suite.Properties))
		for _, prop := range suite.Properties {
			steps = append(steps, syntax.SimulationStep{Expression: prop, Line: suite.Line})
		}
	}
	compiled := make([]compiledSimStep, 0, len(steps))
	for _, step := range steps {
		node, err := syntax.ParseExpr(step.Expression)
		if err != nil {
			return nil, err
		}
		compiled = append(compiled, compiledSimStep{name: step.Name, source: step.Expression, expr: node, line: step.Line})
	}
	return compiled, nil
}

func (v executableVerifier) simulation(e entry, suite syntax.Simulation, names map[string]concreteValue, report *Report) *Diagnostic {
	steps, err := compileSimulationSteps(suite)
	if err != nil {
		return executableFailure(e, "simulate", "simulate", suite.Line, suite.Start, nil, nil, nil, err.Error())
	}
	for offset := range suite.Seeds {
		seed := suite.Start + uint64(offset)
		run, diagnostic := v.simulateSeed(e, suite, steps, names, seed)
		if diagnostic != nil {
			return diagnostic
		}
		if offset == 0 {
			replay, diagnostic := v.simulateSeed(e, suite, steps, names, seed)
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

func (v executableVerifier) simulateSeed(e entry, suite syntax.Simulation, steps []compiledSimStep, names map[string]concreteValue, seed uint64) (*concreteRun, *Diagnostic) {
	host := newVirtualHost(seed)
	bindings := maps.Clone(names)
	if bindings == nil {
		bindings = make(map[string]concreteValue)
	}
	scope := v.scope(e, host, bindings)
	for _, prestate := range suite.Given {
		if err := host.setup(prestate); err != nil {
			return nil, executableFailure(e, "simulate", "simulate", suite.Line, seed, nil, prestate, nil, err.Error())
		}
	}
	for _, step := range steps {
		if err := scope.run.ctx.Err(); err != nil {
			return nil, executableFailure(e, "simulate", "simulate", step.line, seed, nil, step.source, nil, err.Error())
		}
		if step.name != "" {
			val, err := scope.value(step.expr)
			if err != nil {
				inputs, actual := scope.lastInvocation()
				return nil, executableFailure(e, "simulate", "simulate", step.line, seed, inputs, step.source, actual, fmt.Sprintf("binding %s: %v", step.name, err))
			}
			scope.names[step.name] = val
			continue
		}
		passed, err := scope.boolean(step.expr)
		if err != nil {
			inputs, actual := scope.lastInvocation()
			return nil, executableFailure(e, "simulate", "simulate", step.line, seed, inputs, step.source, actual, fmt.Sprintf("property %q: %v", step.source, err))
		}
		if !passed {
			inputs, actual := scope.lastInvocation()
			return nil, executableFailure(e, "simulate", "simulate", step.line, seed, inputs, step.source, actual, fmt.Sprintf("property falsified: %s", step.source))
		}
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
