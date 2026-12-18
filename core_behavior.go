package storeypole

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	coreSignature   = regexp.MustCompile("^`([A-Za-z_][A-Za-z0-9_]*)\\((.*)\\)\\s*->\\s*([^`]+)`$")
	coreIdentifier  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	resultTokens    = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|[A-Za-z_][A-Za-z0-9_]*|\.`)
	fuzzHeading     = regexp.MustCompile(`^Fuzz\s*\(([0-9]+)\s+runs(?:\s*,\s*(.+))?\)$`)
	simulateHeading = regexp.MustCompile(`^Simulate\s*\(([0-9]+)\s+seeds(?:\s*,\s*seed_start:\s*([0-9]+))?\)$`)
)

func headingGroups(lines []coreLine, marker string) ([]coreSection, error) {
	var groups []coreSection
	for _, line := range lines {
		if strings.HasPrefix(line.text, marker) {
			groups = append(groups, coreSection{heading: line})
		} else if len(groups) == 0 {
			return nil, line.errorf("expected a %s heading", strings.TrimSpace(marker))
		} else {
			groups[len(groups)-1].lines = append(groups[len(groups)-1].lines, line)
		}
	}
	return groups, nil
}

func coreFunctions(model *DocumentAST, lines []coreLine) error {
	groups, err := headingGroups(lines, "### ")
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	for _, group := range groups {
		fn, err := coreFunctionSignature(group.heading)
		if err != nil {
			return err
		}
		if seen[fn.Name] {
			return group.heading.errorf("duplicate function %s", fn.Name)
		}
		seen[fn.Name] = true
		if err := coreFunctionBody(model, &fn, group.lines); err != nil {
			return err
		}
		model.Functions = append(model.Functions, fn)
	}
	return nil
}

func coreFunctionSignature(line coreLine) (FunctionAST, error) {
	parts := coreSignature.FindStringSubmatch(strings.TrimPrefix(line.text, "### "))
	if parts == nil {
		return FunctionAST{}, line.errorf("malformed function signature %q", line.text)
	}
	fn := FunctionAST{Name: parts[1], Return: strings.TrimSpace(parts[3]), Line: line.line,
		Parameters: []ParameterAST{}, Contracts: []ContractAST{}, Cases: []CaseAST{}, Scenarios: []any{}, Fuzz: []any{}, Simulate: []any{}}
	seen := map[string]bool{"result": true}
	for _, param := range coreList(parts[2]) {
		name, ty, ok := strings.Cut(param, ":")
		name, ty = strings.TrimSpace(name), strings.TrimSpace(ty)
		if !ok || !coreIdentifier.MatchString(name) || seen[name] || ty == "" {
			return FunctionAST{}, line.errorf("invalid, reserved, or duplicate parameter %q", name)
		}
		seen[name] = true
		fn.Parameters = append(fn.Parameters, ParameterAST{Name: name, Type: ty})
	}
	return fn, nil
}

func coreList(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var items []string
	depth, start := 0, 0
	for i, c := range text {
		switch c {
		case '(', '[', '<', '{':
			depth++
		case ')', ']', '>', '}':
			depth--
		case ',':
			if depth == 0 {
				items = append(items, strings.TrimSpace(text[start:i]))
				start = i + 1
			}
		}
	}
	return append(items, strings.TrimSpace(text[start:]))
}

func coreFunctionBody(model *DocumentAST, fn *FunctionAST, lines []coreLine) error {
	var split int
	for split < len(lines) && !strings.HasPrefix(lines[split].text, "#### ") {
		split++
	}
	if err := coreFunctionClauses(fn, lines[:split]); err != nil {
		return err
	}
	groups, err := headingGroups(lines[split:], "#### ")
	if err != nil {
		return err
	}
	for _, body := range groups {
		if err := coreSubsection(model, fn, body); err != nil {
			return err
		}
	}
	return nil
}

func coreFunctionClauses(fn *FunctionAST, lines []coreLine) error {
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.HasPrefix(line.text, "|") {
			next, err := coreTable(fn, lines, i)
			if err != nil {
				return err
			}
			i = next - 1
			continue
		}
		if strings.HasPrefix(line.text, "- ") && !paramPattern.MatchString(line.text) {
			clause, err := coreContract(line)
			if err != nil {
				return err
			}
			fn.Contracts = append(fn.Contracts, clause)
		}
	}
	return nil
}

func coreContract(line coreLine) (ContractAST, error) {
	if parts := clausePattern.FindStringSubmatch(line.text); parts != nil {
		kind := strings.ToLower(parts[1])
		if kind == "given" && mentionsResult(parts[2]) {
			return ContractAST{}, line.errorf("result is out of scope in a Given clause")
		}
		return ContractAST{Kind: kind, Expr: parts[2], Line: line.line}, nil
	}
	if parts := whenPattern.FindStringSubmatch(line.text); parts != nil {
		if mentionsResult(parts[1]) {
			return ContractAST{}, line.errorf("result is out of scope in a When condition")
		}
		return ContractAST{Kind: "when_returns", Condition: parts[1], Expr: parts[2], Line: line.line}, nil
	}
	return ContractAST{}, line.errorf("unsupported or malformed contract %q", line.text)
}

func mentionsResult(text string) bool {
	previous := ""
	for _, token := range resultTokens.FindAllString(text, -1) {
		if token == "result" && previous != "." {
			return true
		}
		previous = token
	}
	return false
}

func coreTable(fn *FunctionAST, lines []coreLine, start int) (int, error) {
	if fn.Examples != nil || start+1 >= len(lines) {
		return start, lines[start].errorf("duplicate or incomplete example table")
	}
	headers := coreCells(lines[start].text)
	separator := coreCells(lines[start+1].text)
	if len(headers) == 0 || len(separator) != len(headers) {
		return start, lines[start].errorf("example header and separator widths differ")
	}
	for _, cell := range separator {
		if !separatorPattern.MatchString(cell) {
			return start, lines[start+1].errorf("malformed example table separator")
		}
	}
	examples := &ExampleAST{Headers: headers, Rows: [][]string{}}
	i := start + 2
	for ; i < len(lines) && strings.HasPrefix(lines[i].text, "|"); i++ {
		row := coreCells(lines[i].text)
		if len(row) != len(headers) {
			return i, lines[i].errorf("example row width differs from the header")
		}
		examples.Rows = append(examples.Rows, row)
	}
	fn.Examples = examples
	return i, nil
}

func coreCells(line string) []string {
	if !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") || len(line) < 3 {
		return nil
	}
	var cells []string
	var cell strings.Builder
	for i := 1; i < len(line)-1; i++ {
		if line[i] == '\\' && line[i+1] == '|' && i+1 < len(line)-1 {
			i++
			cell.WriteByte('|')
		} else if line[i] == '|' {
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		} else {
			cell.WriteByte(line[i])
		}
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

func coreSubsection(model *DocumentAST, fn *FunctionAST, body coreSection) error {
	head := strings.TrimSpace(strings.TrimPrefix(body.heading.text, "#### "))
	switch {
	case head == "State Machine":
		if err := coreDiagram(model, body, "state machine", head); err != nil {
			return err
		}
		model.StateMachines[len(model.StateMachines)-1].(map[string]any)["target_method"] = fn.Name
	case strings.HasPrefix(head, "Case:"):
		c, err := coreCase(body, strings.TrimSpace(strings.TrimPrefix(head, "Case:")))
		if err != nil {
			return err
		}
		fn.Cases = append(fn.Cases, c)
	case strings.HasPrefix(head, "Scenario:"):
		return coreScenario(fn, body, strings.TrimSpace(strings.TrimPrefix(head, "Scenario:")))
	case strings.HasPrefix(head, "Fuzz"):
		return coreFuzz(fn, body, fuzzHeading.FindStringSubmatch(head))
	case strings.HasPrefix(head, "Simulate"):
		return coreSimulate(fn, body, simulateHeading.FindStringSubmatch(head))
	default:
		return body.heading.errorf("unknown behavior subsection %q", head)
	}
	return nil
}

func coreCase(body coreSection, label string) (CaseAST, error) {
	result := CaseAST{Label: label, Bindings: make(map[string]string)}
	for i := 0; i < len(body.lines); i++ {
		line := body.lines[i]
		name, value, ok := strings.Cut(strings.TrimPrefix(line.text, "- "), ":")
		name, value = backtickValue(name), backtickValue(value)
		if _, duplicate := result.Bindings[name]; !ok || name == "" || duplicate {
			return result, line.errorf("malformed or duplicate case binding")
		}
		if value == "" {
			i++
			if i >= len(body.lines) || body.lines[i].fence == "" {
				return result, line.errorf("case binding needs a fenced value")
			}
			value = body.lines[i].body
		}
		result.Bindings[name] = value
	}
	return result, nil
}

func coreScenario(fn *FunctionAST, body coreSection, label string) error {
	steps := []map[string]string{}
	for _, line := range body.lines {
		kind, value, ok := strings.Cut(strings.TrimPrefix(line.text, "- "), " ")
		if !strings.HasPrefix(line.text, "- ") || !ok || (kind != "Given" && kind != "When" && kind != "Then") || backtickValue(value) == "" {
			return line.errorf("expected a Core Given, When, or Then scenario step")
		}
		steps = append(steps, map[string]string{"kind": strings.ToLower(kind), "expression": backtickValue(value)})
	}
	fn.Scenarios = append(fn.Scenarios, map[string]any{"label": label, "steps": steps})
	return nil
}

func coreFuzz(fn *FunctionAST, body coreSection, match []string) error {
	if match == nil {
		return body.heading.errorf("malformed Fuzz heading")
	}
	runs, err := strconv.Atoi(match[1])
	if err != nil || runs < 1 || runs > 10000 {
		return body.heading.errorf("Fuzz runs must be in 1..=10000")
	}
	generators := make(map[string]string)
	for _, item := range coreList(match[2]) {
		key, value, ok := strings.Cut(item, ":")
		key, value = backtickValue(key), strings.TrimSpace(value)
		if !ok || !coreIdentifier.MatchString(key) || value == "" || generators[key] != "" {
			return body.heading.errorf("malformed or duplicate fuzz generator %q", item)
		}
		generators[key] = value
	}
	properties := []string{}
	for _, line := range body.lines {
		value, ok := coreProperty(line)
		if !ok {
			return line.errorf("expected a backtick-delimited fuzz property")
		}
		properties = append(properties, value)
	}
	fn.Fuzz = append(fn.Fuzz, map[string]any{"runs": runs, "generators": generators, "properties": properties})
	return nil
}

func coreSimulate(fn *FunctionAST, body coreSection, match []string) error {
	if match == nil {
		return body.heading.errorf("malformed Simulate heading")
	}
	seeds, err := strconv.Atoi(match[1])
	if err != nil || seeds < 1 || seeds > 10000 {
		return body.heading.errorf("Simulate seeds must be in 1..=10000")
	}
	var start uint64
	if match[2] != "" {
		start, err = strconv.ParseUint(match[2], 10, 64)
		if err != nil || start+uint64(seeds-1) < start {
			return body.heading.errorf("invalid simulation seed range")
		}
	}
	given, properties := []string{}, []string{}
	for _, line := range body.lines {
		if strings.HasPrefix(line.text, "- Given ") && len(properties) == 0 {
			value, ok := coreProperty(coreLine{text: "- " + strings.TrimPrefix(line.text, "- Given ")})
			if !ok || strings.TrimSpace(strings.SplitN(value, "=", 2)[0]) == "seed" {
				return line.errorf("invalid simulation pre-state directive")
			}
			given = append(given, value)
			continue
		}
		value, ok := coreProperty(line)
		if !ok {
			return line.errorf("expected a backtick-delimited simulation property")
		}
		properties = append(properties, value)
	}
	if len(properties) == 0 {
		return body.heading.errorf("simulation must declare a property")
	}
	fn.Simulate = append(fn.Simulate, map[string]any{"seeds": seeds, "seed_start": start, "given": given, "faults": []string{}, "properties": properties})
	return nil
}

func coreProperty(line coreLine) (string, bool) {
	value, ok := strings.CutPrefix(line.text, "- `")
	if !ok || !strings.HasSuffix(value, "`") {
		return "", false
	}
	value = strings.TrimSuffix(value, "`")
	return value, strings.TrimSpace(value) != ""
}
