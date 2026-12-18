package syntax

import (
	"math"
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
		if (kind == "Given" && called) || (kind == "Then" && !called) {
			return suite, line.Errorf("scenario setup must precede invocations and assertions must follow an invocation")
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

type Simulation struct {
	Line       int
	Seeds      int
	Start      uint64
	Given      []string
	Properties []string
}

func (s Simulation) AST() map[string]any {
	return map[string]any{"seeds": s.Seeds, "seed_start": s.Start, "given": s.Given, "faults": []string{}, "properties": s.Properties}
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
	suite.Properties, err = coreProperties(body.Heading, lines, "simulation")
	return suite, err
}
