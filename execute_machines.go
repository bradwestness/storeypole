package storeypole

import (
	"fmt"
	"math/big"
	"slices"
)

func (v executableVerifier) stateMachine(e entry, suite machineSuite, names map[string]concreteValue) *Diagnostic {
	target, exists := v.machineTarget(suite)
	if !exists || !machineSignature(target) {
		return machineFailure(e, suite, nil, nil, nil, "state machine requires a specified step(State, Event) returning (State, error)")
	}
	states := target.enums[target.params[0].goType]
	events := target.enums[target.params[1].goType]
	if err := suite.compareDiagram(states, events); err != nil {
		return machineFailure(e, suite, nil, nil, nil, err.Error())
	}
	for _, state := range states.members {
		for _, event := range events.members {
			if d := v.machinePair(target, suite, state, event); d != nil {
				return d
			}
		}
		if suite.terminal != "" {
			if d := v.machineTerminal(target, suite, state); d != nil {
				return d
			}
		}
	}
	return nil
}

func (v executableVerifier) machineTarget(suite machineSuite) (entry, bool) {
	if suite.target != "" {
		e, exists := v.entries[suite.target]
		return e, exists
	}
	var names []string
	for name, e := range v.entries {
		if machineSignature(e) {
			names = append(names, name)
		}
	}
	if len(names) != 1 {
		return entry{}, false
	}
	return v.entries[names[0]], true
}

func machineSignature(e entry) bool {
	return e.caps&^capAlloc == 0 && len(e.params) == 2 && e.withError && e.result == e.params[0].goType &&
		e.enums[e.params[0].goType] != nil && e.enums[e.params[1].goType] != nil
}

func (v executableVerifier) machinePair(e entry, suite machineSuite, state, event enumMember) *Diagnostic {
	host := newVirtualHost(0)
	scope := v.scope(e, host, nil)
	args := []concreteValue{concreteInt(state.value, 0), concreteInt(event.value, 0)}
	current, err := scope.run.invoke(e, args)
	inputs := map[string]any{"state": state.name, "event": event.name}
	expected := suite.transitions[machineInput{state.name, event.name}]
	if err != nil {
		return machineFailure(e, suite, inputs, expected, nil, err.Error())
	}
	if len(current.output) != 2 {
		return machineFailure(e, suite, inputs, expected, nil, "transition returned an invalid tuple")
	}
	returned, ok := current.output[0].data.(*big.Int)
	if !ok || !returned.IsInt64() {
		return machineFailure(e, suite, inputs, expected, nil, "transition returned an invalid state")
	}
	actual := e.enums[e.result].nameOf(returned.Int64())
	accepted := current.output[1].data == nil
	if (expected == "" && accepted) || (expected != "" && (!accepted || actual != expected)) {
		want := "rejected"
		if expected != "" {
			want = expected
		}
		return machineFailure(e, suite, inputs, want, map[string]any{"state": actual, "accepted": accepted}, "transition violates the closed-world state diagram")
	}
	return nil
}

func (v executableVerifier) machineTerminal(e entry, suite machineSuite, state enumMember) *Diagnostic {
	terminal, ok := v.entries[suite.terminal]
	want := suite.terminals[state.name]
	inputs := map[string]any{"state": state.name}
	if !ok || len(terminal.params) != 1 || terminal.params[0].goType != e.params[0].goType ||
		!slices.Equal(terminal.resultTypes(), []string{"bool"}) || terminal.caps&^capAlloc != 0 {
		return machineFailure(e, suite, inputs, want, nil, "terminal check requires a deterministic specified function with signature State -> bool")
	}
	scope := v.scope(terminal, newVirtualHost(0), nil)
	current, err := scope.run.invoke(terminal, []concreteValue{concreteInt(state.value, 0)})
	if err != nil {
		return machineFailure(e, suite, inputs, want, nil, err.Error())
	}
	actual := invocationValue(current).report()
	if actual != want {
		return machineFailure(e, suite, inputs, want, actual, "terminal check disagrees with the state diagram")
	}
	return nil
}

func machineFailure(e entry, suite machineSuite, inputs map[string]any, expected, actual any, message string) *Diagnostic {
	return executableFailure(e, "scenario", "fsm", suite.line, 0, inputs, expected, actual, fmt.Sprintf("state machine: %s", message))
}
