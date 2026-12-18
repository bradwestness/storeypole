package storeypole

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type machineSuite struct {
	ast         map[string]any
	line        int
	target      string
	terminal    string
	initial     string
	terminals   map[string]bool
	states      map[string]bool
	events      map[string]bool
	transitions map[machineInput]string
}

type machineInput struct {
	state string
	event string
}

var machineArrow = regexp.MustCompile(`^(\[\*\]|[A-Za-z_][A-Za-z0-9_]*)\s*-->\s*(\[\*\]|[A-Za-z_][A-Za-z0-9_]*)(?:\s*:\s*([A-Za-z_][A-Za-z0-9_]*))?$`)
var machineState = regexp.MustCompile(`^state\s+([A-Za-z_][A-Za-z0-9_]*)$`)

func parseMachine(body syntax.Section, target string) (machineSuite, error) {
	var model syntax.DocumentAST
	if err := syntax.ReadDiagram(&model, body, "state machine", "State Machine"); err != nil {
		return machineSuite{}, err
	}
	ast := model.StateMachines[0].(map[string]any)
	if target == "" {
		target, _ = ast["target_method"].(string)
	} else {
		ast["target_method"] = target
	}
	if accepted, explicit := ast["accepted_variant"]; explicit && accepted != "Applied" {
		return machineSuite{}, body.Heading.Errorf("the Go error-tuple transition profile uses Applied as its accepted variant")
	}
	if rejected, explicit := ast["rejected_variant"]; explicit && rejected != "Rejected" {
		return machineSuite{}, body.Heading.Errorf("the Go error-tuple transition profile uses Rejected as its rejected variant")
	}
	terminal, _ := ast["terminal_check"].(string)
	m := machineSuite{ast: ast, line: body.Heading.Number, target: target, terminal: terminal,
		terminals: make(map[string]bool), states: make(map[string]bool), events: make(map[string]bool),
		transitions: make(map[machineInput]string)}
	for _, line := range body.Lines {
		if line.Fence == "mermaid" {
			err := m.read(line)
			return m, err
		}
	}
	return m, body.Heading.Errorf("state machine requires a Mermaid diagram")
}

func (m *machineSuite) read(fence syntax.Line) error {
	head := true
	for offset, raw := range strings.Split(fence.Body, "\n") {
		line := syntax.Line{Text: strings.TrimSpace(raw), Number: fence.Number + offset + 1}
		if line.Text == "" || strings.HasPrefix(line.Text, "%%") {
			continue
		}
		if head {
			head = false
			continue
		}
		if state := machineState.FindStringSubmatch(line.Text); state != nil {
			m.states[state[1]] = true
			continue
		}
		edge := machineArrow.FindStringSubmatch(line.Text)
		if edge == nil {
			return line.Errorf("invalid state machine instruction %q", line.Text)
		}
		if err := m.edge(edge[1], edge[2], edge[3]); err != nil {
			return line.Errorf("%v", err)
		}
	}
	if len(m.states) == 0 || len(m.events) == 0 {
		return fence.Errorf("state machine must declare states and transition events")
	}
	return nil
}

func (m *machineSuite) edge(from, to, event string) error {
	switch {
	case from == "[*]":
		if m.initial != "" || to == "[*]" || event != "" {
			return fmt.Errorf("invalid or duplicate initial-state marker")
		}
		m.initial, m.states[to] = to, true
	case to == "[*]":
		if m.terminals[from] || event != "" {
			return fmt.Errorf("invalid or duplicate terminal-state marker")
		}
		m.terminals[from], m.states[from] = true, true
	default:
		if event == "" {
			return fmt.Errorf("transition must name an event")
		}
		key := machineInput{state: from, event: event}
		if m.transitions[key] != "" {
			return fmt.Errorf("duplicate transition for %s and %s", from, event)
		}
		m.states[from], m.states[to], m.events[event] = true, true, true
		m.transitions[key] = to
	}
	return nil
}

func (m machineSuite) compareDiagram(states, events *enumDefinition) error {
	if err := enumParity("state", states, m.states); err != nil {
		return err
	}
	if err := enumParity("event", events, m.events); err != nil {
		return err
	}
	for _, input := range sortedMachineInputs(m.transitions) {
		if m.terminals[input.state] {
			return fmt.Errorf("terminal state %s has an outbound transition", input.state)
		}
	}
	if m.initial == "" || len(m.terminals) == 0 {
		return nil
	}
	reachable := map[string]bool{m.initial: true}
	m.walk(reachable, false)
	reachesTerminal := make(map[string]bool, len(m.terminals))
	for terminal := range m.terminals {
		reachesTerminal[terminal] = true
	}
	m.walk(reachesTerminal, true)
	for _, state := range states.members {
		if !reachable[state.name] {
			return fmt.Errorf("state %s is unreachable from %s", state.name, m.initial)
		}
		if !reachesTerminal[state.name] {
			return fmt.Errorf("state %s cannot reach a terminal state", state.name)
		}
	}
	return nil
}

func sortedMachineInputs(transitions map[machineInput]string) []machineInput {
	keys := make([]machineInput, 0, len(transitions))
	for input := range transitions {
		keys = append(keys, input)
	}
	slices.SortFunc(keys, func(a, b machineInput) int {
		if n := strings.Compare(a.state, b.state); n != 0 {
			return n
		}
		return strings.Compare(a.event, b.event)
	})
	return keys
}

func (m machineSuite) walk(seen map[string]bool, backwards bool) {
	for changed := true; changed; {
		changed = false
		for input, target := range m.transitions {
			from, to := input.state, target
			if backwards {
				from, to = to, from
			}
			if seen[from] && !seen[to] {
				seen[to], changed = true, true
			}
		}
	}
}

func enumParity(kind string, enum *enumDefinition, chart map[string]bool) error {
	for _, member := range enum.members {
		if !chart[member.name] {
			return fmt.Errorf("diagram omits declared %s %s", kind, member.name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(chart)) {
		if _, exists := enum.member(name); !exists {
			return fmt.Errorf("diagram %s %s is outside the Go enum", kind, name)
		}
	}
	return nil
}
