package storeypole

import (
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type workloads struct {
	scenarios   []syntax.Scenario
	fuzz        []syntax.Fuzz
	simulations []syntax.Simulation
	sequences   []sequenceSuite
	machines    []machineSuite
}

func (w workloads) empty() bool {
	return len(w.scenarios)+len(w.fuzz)+len(w.simulations)+len(w.sequences)+len(w.machines) == 0
}

func (d *document) subsection() (syntax.Section, error) {
	start := d.next
	d.next++
	for d.next < len(d.lines) && !strings.HasPrefix(strings.TrimSpace(d.peek()), "##") {
		if marker, _ := syntax.OpenFence(strings.TrimSpace(d.peek())); marker != "" {
			end := syntax.FenceEnd(d.lines, d.next+1, marker)
			if end < 0 {
				return syntax.Section{}, d.errorf("unclosed fenced code block")
			}
			d.next = end
		}
		d.next++
	}
	lines, err := syntax.ReadLines(d.lines[start:d.next], start)
	if err != nil {
		return syntax.Section{}, err
	}
	return syntax.Section{Heading: lines[0], Lines: lines[1:]}, nil
}

func (w *workloads) add(body syntax.Section, target string) error {
	head := strings.TrimSpace(strings.TrimPrefix(body.Heading.Text, "#### "))
	switch {
	case strings.HasPrefix(head, "Scenario:"):
		suite, err := syntax.ParseScenario(body, strings.TrimSpace(strings.TrimPrefix(head, "Scenario:")))
		if err == nil {
			w.scenarios = append(w.scenarios, suite)
		}
		return err
	case strings.HasPrefix(head, "Fuzz"):
		suite, err := syntax.ParseFuzz(body, head)
		if err == nil {
			w.fuzz = append(w.fuzz, suite)
		}
		return err
	case strings.HasPrefix(head, "Simulate"):
		suite, err := syntax.ParseSimulation(body, head)
		if err == nil {
			w.simulations = append(w.simulations, suite)
		}
		return err
	case head == "Sequence" || strings.HasPrefix(head, "Sequence:"):
		suite, err := parseSequence(body, head)
		if err == nil {
			w.sequences = append(w.sequences, suite)
		}
		return err
	case head == "State Machine":
		suite, err := parseMachine(body, target)
		if err == nil {
			w.machines = append(w.machines, suite)
		}
		return err
	default:
		return body.Heading.Errorf("unknown Go behavior subsection %q", head)
	}
}

func (d *document) moduleWorkload(spec *specification) error {
	head, top := strings.CutPrefix(d.peek(), "## ")
	if head == "State Machine" && top {
		body, err := d.subsection()
		if err != nil {
			return err
		}
		suite, err := parseMachine(body, "")
		if err == nil {
			spec.machines = append(spec.machines, suite)
		}
		return err
	}
	if !top || (head != "Sequence" && !strings.HasPrefix(head, "Sequence:")) {
		return d.errorf("unsupported Go section %q", d.peek())
	}
	body, err := d.subsection()
	if err != nil {
		return err
	}
	suite, err := parseSequence(body, head)
	if err != nil {
		return err
	}
	spec.sequences = append(spec.sequences, suite)
	return nil
}
