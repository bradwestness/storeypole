package syntax

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type ScenarioStep struct {
	Line       int
	Kind       string
	Expression string
}

type Scenario struct {
	Line  int
	Label string
	Steps []ScenarioStep
}

func (s Scenario) AST() map[string]any {
	steps := make([]map[string]string, 0, len(s.Steps))
	for _, step := range s.Steps {
		steps = append(steps, map[string]string{"kind": strings.ToLower(step.Kind), "expression": step.Expression})
	}
	return map[string]any{"label": s.Label, "steps": steps}
}

func ParseScenario(body Section, label string) (Scenario, error) {
	suite := Scenario{Line: body.Heading.Number, Label: label}
	if label == "" {
		return suite, body.Heading.Errorf("expected a scenario label")
	}
	called := false
	for _, line := range body.Lines {
		kind, value, err := scenarioStep(line)
		if err != nil {
			return suite, err
		}
		if kind == "Then" && !called {
			return suite, line.Errorf("scenario assertions must follow an invocation")
		}
		called = called || kind == "When"
		suite.Steps = append(suite.Steps, ScenarioStep{Line: line.Number, Kind: kind, Expression: value})
	}
	if !called {
		return suite, body.Heading.Errorf("scenario must declare a When step")
	}
	return suite, nil
}

type Fuzz struct {
	Line       int
	Runs       int
	Generators map[string]string
	Properties []string
}

func (s Fuzz) AST() map[string]any {
	return map[string]any{"runs": s.Runs, "generators": s.Generators, "properties": s.Properties}
}

func ParseFuzz(body Section, header string) (Fuzz, error) {
	suite := Fuzz{Line: body.Heading.Number}
	match := fuzzHeading.FindStringSubmatch(header)
	if match == nil {
		return suite, body.Heading.Errorf("malformed Fuzz heading")
	}
	runs, err := strconv.Atoi(match[1])
	if err != nil || runs < 1 || runs > 10000 {
		return suite, body.Heading.Errorf("Fuzz runs must be in 1..=10000")
	}
	suite.Runs = runs
	suite.Generators = make(map[string]string)
	for _, item := range CommaList(match[2]) {
		key, value, ok := strings.Cut(item, ":")
		key, value = UnwrapCode(key), strings.TrimSpace(value)
		if !ok || !coreIdentifier.MatchString(key) || suite.Generators[key] != "" || !validFuzzGenerator(value) {
			return suite, body.Heading.Errorf("malformed or duplicate fuzz generator %q", item)
		}
		suite.Generators[key] = value
	}
	suite.Properties, err = coreProperties(body.Heading, body.Lines, "fuzz")
	return suite, err
}

// CheckSingleRunFuzz rejects a 1-run Fuzz block when any standard generator
// declares distinct endpoints after substituting module constants (Core §8.4).
func CheckSingleRunFuzz(suite Fuzz, constants map[string]string) error {
	if suite.Runs != 1 {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(suite.Generators)) {
		spec := suite.Generators[name]
		_, tail, ok := strings.Cut(spec, "(")
		args, ends := strings.CutSuffix(tail, ")")
		if !ok || !ends {
			continue
		}
		for _, r := range CommaList(args) {
			lo, hi, split := strings.Cut(r, "..=")
			if !split {
				continue
			}
			a, aOK := parseFuzzBound(lo, constants)
			b, bOK := parseFuzzBound(hi, constants)
			if aOK && bOK && a != b {
				return (Line{Number: suite.Line}).Errorf("1-run Fuzz generator %s has distinct endpoints (%s)", name, r)
			}
		}
	}
	return nil
}

func parseFuzzBound(token string, constants map[string]string) (int64, bool) {
	token = strings.TrimSpace(token)
	if value, ok := constants[token]; ok {
		token = value
	}
	n, err := ParseSigned(token, 64)
	return n, err == nil
}

// SimulationBinding records an immutable `let <ident> = <expr>` binding in #### Simulate.
type SimulationBinding struct {
	Name       string
	Expression string
	Line       int
}

// SimulationStep preserves lexical order of `let` bindings and property assertions in #### Simulate.
type SimulationStep struct {
	Name       string
	Expression string
	Line       int
}

var simLetPattern = regexp.MustCompile(`^let\s+([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.+)$`)

type Simulation struct {
	Line       int
	Seeds      int
	Start      uint64
	Given      []string
	Bindings   []SimulationBinding
	Properties []string
	Steps      []SimulationStep
}

func (s Simulation) AST() map[string]any {
	out := map[string]any{"seeds": s.Seeds, "seed_start": s.Start, "given": s.Given, "faults": []string{}, "properties": s.Properties}
	if len(s.Bindings) > 0 {
		bindings := make([]map[string]any, 0, len(s.Bindings))
		for _, b := range s.Bindings {
			bindings = append(bindings, map[string]any{"name": b.Name, "expression": b.Expression, "line": b.Line})
		}
		out["bindings"] = bindings
	}
	return out
}

func ParseSimulation(body Section, header string) (Simulation, error) {
	suite := Simulation{Line: body.Heading.Number, Start: 1}
	match := simulateHeading.FindStringSubmatch(header)
	if match == nil {
		return suite, body.Heading.Errorf("malformed Simulate heading")
	}
	seeds, err := strconv.Atoi(match[1])
	if err != nil || seeds < 1 || seeds > 10000 {
		return suite, body.Heading.Errorf("Simulate seeds must be in 1..=10000")
	}
	suite.Seeds = seeds
	if match[2] != "" {
		suite.Start, err = strconv.ParseUint(match[2], 10, 63)
		if err != nil || suite.Start > math.MaxInt64-uint64(seeds-1) {
			return suite, body.Heading.Errorf("invalid simulation seed range")
		}
	}
	given, lines, err := simulationSetup(body.Lines)
	if err != nil {
		return suite, err
	}
	suite.Given = given
	if err := parseSimulationBody(body.Heading, lines, &suite); err != nil {
		return suite, err
	}
	return suite, nil
}

func parseSimulationBody(heading Line, lines []Line, suite *Simulation) error {
	seen := make(map[string]bool)
	for _, line := range lines {
		if strings.HasPrefix(line.Text, "- Given ") {
			return line.Errorf("Simulate '- Given' directives must appear before bindings and property bullets")
		}
		text, bullet := strings.CutPrefix(line.Text, "- ")
		value, code := Code(text)
		if !bullet || !code {
			return line.Errorf("expected a backtick-delimited simulation property or let binding")
		}
		trimmed := strings.TrimSpace(value)
		if trimmed == "let" || strings.HasPrefix(trimmed, "let ") {
			if err := addSimulationBinding(line, trimmed, seen, suite); err != nil {
				return err
			}
			continue
		}
		if err := CheckExpr(line, value, false); err != nil {
			return err
		}
		suite.Properties = append(suite.Properties, value)
		suite.Steps = append(suite.Steps, SimulationStep{Expression: value, Line: line.Number})
	}
	if len(suite.Properties) == 0 {
		return heading.Errorf("simulation must declare a property")
	}
	return nil
}

func addSimulationBinding(line Line, trimmed string, seen map[string]bool, suite *Simulation) error {
	match := simLetPattern.FindStringSubmatch(trimmed)
	if match == nil {
		return line.Errorf("malformed Simulate 'let' binding %q", trimmed)
	}
	name, rhs := match[1], strings.TrimSpace(match[2])
	if strings.EqualFold(name, "result") {
		return line.Errorf("Simulate 'let' binding must not use reserved name 'result'")
	}
	if seen[name] {
		return line.Errorf("duplicate Simulate 'let' binding %q", name)
	}
	if err := CheckExpr(line, rhs, false); err != nil {
		return fmt.Errorf("line %d: invalid Simulate 'let' initializer: %w", line.Number, err)
	}
	seen[name] = true
	suite.Bindings = append(suite.Bindings, SimulationBinding{Name: name, Expression: rhs, Line: line.Number})
	suite.Steps = append(suite.Steps, SimulationStep{Name: name, Expression: rhs, Line: line.Number})
	return nil
}
