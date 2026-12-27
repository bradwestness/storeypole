package syntax

import (
	"regexp"
	"slices"
	"strings"
)

var (
	coreSignature   = regexp.MustCompile("^`([A-Za-z_][A-Za-z0-9_]*(?:::[A-Za-z_][A-Za-z0-9_]*)*)\\((.*)\\)\\s*->\\s*([^`]+)`$")
	coreIdentifier  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	fuzzHeading     = regexp.MustCompile(`^Fuzz\s*\(([0-9]+)\s+runs(?:\s*,\s*(.+))?\)$`)
	simulateHeading = regexp.MustCompile(`^Simulate\s*\(([0-9]+)\s+seeds(?:\s*,\s*seed_start:\s*([0-9]+))?\)$`)
)

func headingGroups(lines []Line, marker string) ([]Section, error) {
	var groups []Section
	for _, line := range lines {
		if strings.HasPrefix(line.Text, marker) {
			groups = append(groups, Section{Heading: line})
		} else if len(groups) == 0 {
			return nil, line.Errorf("expected a %s heading", strings.TrimSpace(marker))
		} else {
			groups[len(groups)-1].Lines = append(groups[len(groups)-1].Lines, line)
		}
	}
	return groups, nil
}

func coreFunctions(model *DocumentAST, lines []Line) error {
	groups, err := headingGroups(lines, "### ")
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	for _, group := range groups {
		fn, err := coreFunctionSignature(group.Heading)
		if err != nil {
			return err
		}
		if seen[fn.Name] {
			return group.Heading.Errorf("duplicate function %s", fn.Name)
		}
		if model.Kind == "tests" && (len(fn.Parameters) != 0 || (fn.Return != "bool" && fn.Return != "unit")) {
			return group.Heading.Errorf("test functions must take no arguments and return bool or unit")
		}
		seen[fn.Name] = true
		if err := coreFunctionBody(model, &fn, group.Lines); err != nil {
			return err
		}
		model.Functions = append(model.Functions, fn)
	}
	return nil
}

func coreFunctionSignature(line Line) (FunctionAST, error) {
	parts := coreSignature.FindStringSubmatch(strings.TrimPrefix(line.Text, "### "))
	if parts == nil {
		return FunctionAST{}, line.Errorf("malformed function signature %q", line.Text)
	}
	fn := FunctionAST{Name: parts[1], Return: strings.TrimSpace(parts[3]), Line: line.Number,
		Parameters: []ParameterAST{}, Contracts: []ContractAST{}, Cases: []CaseAST{}, Scenarios: []any{}, Fuzz: []any{}, Simulate: []any{}}
	seen := map[string]bool{"result": true}
	for _, param := range CommaList(parts[2]) {
		name, ty, ok := strings.Cut(param, ":")
		name, ty = strings.TrimSpace(name), strings.TrimSpace(ty)
		if !ok || !coreIdentifier.MatchString(name) || seen[name] || ty == "" {
			return FunctionAST{}, line.Errorf("invalid, reserved, or duplicate parameter %q", name)
		}
		seen[name] = true
		fn.Parameters = append(fn.Parameters, ParameterAST{Name: name, Type: ty})
	}
	return fn, nil
}

func CommaList(text string) []string {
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

func coreFunctionBody(model *DocumentAST, fn *FunctionAST, lines []Line) error {
	var split int
	for split < len(lines) && !strings.HasPrefix(lines[split].Text, "#### ") {
		split++
	}
	if err := coreFunctionClauses(model.Kind, fn, lines[:split]); err != nil {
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

func coreFunctionClauses(kind string, fn *FunctionAST, lines []Line) error {
	prose := []string{}
	capturing := true
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		switch {
		case strings.HasPrefix(line.Text, "|"):
			capturing = false
			next, err := coreTable(fn, lines, i)
			if err != nil {
				return err
			}
			i = next - 1
		case strings.HasPrefix(line.Text, "- "):
			capturing = false
			if err := coreFunctionBullet(kind, fn, line); err != nil {
				return err
			}
		case capturing && line.Fence == "":
			prose = append(prose, line.Text)
		}
	}
	fn.Description = strings.Join(prose, "\n")
	return nil
}

func coreFunctionBullet(kind string, fn *FunctionAST, line Line) error {
	if reason, matched, err := ParseUnchecked(line.Text); matched {
		if err != nil {
			return line.Errorf("%v", err)
		}
		if kind != "behavior" {
			return line.Errorf("'- Unchecked:' is only valid on ## Behavior exports")
		}
		if fn.UncheckedReason != "" {
			return line.Errorf("duplicate '- Unchecked:' directive on %q", fn.Name)
		}
		fn.UncheckedReason = reason
		return nil
	}
	if parts := paramPattern.FindStringSubmatch(line.Text); parts != nil {
		name := parts[1]
		if !slices.ContainsFunc(fn.Parameters, func(param ParameterAST) bool { return param.Name == name }) {
			return line.Errorf("unknown documented parameter %q", name)
		}
		if fn.ParameterDocs == nil {
			fn.ParameterDocs = make(map[string]string)
		}
		if _, known := fn.ParameterDocs[name]; known {
			return line.Errorf("duplicate documentation for parameter %q", name)
		}
		_, prose, _ := strings.Cut(line.Text, ":")
		fn.ParameterDocs[name] = strings.TrimSpace(prose)
		return nil
	}
	clause, err := coreContract(line)
	if err != nil {
		return err
	}
	fn.Contracts = append(fn.Contracts, clause)
	return nil
}

func coreContract(line Line) (ContractAST, error) {
	if parts := clausePattern.FindStringSubmatch(line.Text); parts != nil {
		kind := strings.ToLower(parts[1])
		if err := CheckExpr(line, parts[2], kind == "given"); err != nil {
			return ContractAST{}, err
		}
		return ContractAST{Kind: kind, Expr: parts[2], Line: line.Number}, nil
	}
	if parts := whenPattern.FindStringSubmatch(line.Text); parts != nil {
		for i := 1; i <= 2; i++ {
			if err := CheckExpr(line, parts[i], i == 1); err != nil {
				return ContractAST{}, err
			}
		}
		return ContractAST{Kind: "when_returns", Condition: parts[1], Expr: parts[2], Line: line.Number}, nil
	}
	return ContractAST{}, line.Errorf("unsupported or malformed contract %q", line.Text)
}

func coreTable(fn *FunctionAST, lines []Line, start int) (int, error) {
	if fn.Examples != nil || start+1 >= len(lines) {
		return start, lines[start].Errorf("duplicate or incomplete example table")
	}
	headers := Cells(lines[start].Text)
	separator := Cells(lines[start+1].Text)
	if len(headers) == 0 || len(separator) != len(headers) {
		return start, lines[start].Errorf("example header and separator widths differ")
	}
	if err := coreTableHeaders(fn, headers, lines[start]); err != nil {
		return start, err
	}
	for _, cell := range separator {
		if !separatorPattern.MatchString(cell) {
			return start, lines[start+1].Errorf("malformed example table separator")
		}
	}
	examples := &ExampleAST{Headers: headers, Rows: [][]string{}}
	i := start + 2
	for ; i < len(lines) && strings.HasPrefix(lines[i].Text, "|"); i++ {
		row := Cells(lines[i].Text)
		if len(row) != len(headers) {
			return i, lines[i].Errorf("example row width differs from the header")
		}
		examples.Rows = append(examples.Rows, row)
	}
	fn.Examples = examples
	return i, nil
}

func coreTableHeaders(fn *FunctionAST, headers []string, line Line) error {
	required := coreExampleBindings(fn)
	seen := make(map[string]bool)
	for i, header := range headers {
		header = UnwrapCode(header)
		if seen[header] || (!slices.Contains(required, header) && header != "seed" && header != "stdin" && header != "stdout" && header != "stderr") {
			return line.Errorf("unexpected or duplicate example column %q", header)
		}
		seen[header], headers[i] = true, header
	}
	for _, name := range required {
		if !seen[name] {
			return line.Errorf("missing example column %q", name)
		}
	}
	return nil
}

func coreExampleBindings(fn *FunctionAST) []string {
	var names []string
	for _, param := range fn.Parameters {
		names = append(names, param.Name)
	}
	if fn.Return != "unit" {
		names = append(names, "returns")
	}
	return names
}

func Cells(line string) []string {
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

func coreSubsection(model *DocumentAST, fn *FunctionAST, body Section) error {
	head := strings.TrimSpace(strings.TrimPrefix(body.Heading.Text, "#### "))
	switch {
	case head == "State Machine":
		if err := ReadDiagram(model, body, "state machine", head); err != nil {
			return err
		}
		model.StateMachines[len(model.StateMachines)-1].(map[string]any)["target_method"] = fn.Name
	case head == "Sequence" || strings.HasPrefix(head, "Sequence:"):
		return ReadDiagram(model, body, "sequence", head)
	case strings.HasPrefix(head, "Case:"):
		c, err := coreCase(fn, body, strings.TrimSpace(strings.TrimPrefix(head, "Case:")))
		if err != nil {
			return err
		}
		fn.Cases = append(fn.Cases, c)
	case strings.HasPrefix(head, "Scenario:"):
		return coreScenario(fn, body, strings.TrimSpace(strings.TrimPrefix(head, "Scenario:")))
	case strings.HasPrefix(head, "Fuzz"):
		return coreFuzz(model, fn, body, head)
	case strings.HasPrefix(head, "Simulate"):
		return coreSimulate(fn, body, head)
	default:
		return body.Heading.Errorf("unknown behavior subsection %q", head)
	}
	return nil
}

func coreCase(fn *FunctionAST, body Section, label string) (CaseAST, error) {
	result := CaseAST{Label: label, Bindings: make(map[string]string)}
	for i := 0; i < len(body.Lines); i++ {
		line := body.Lines[i]
		name, value, ok := strings.Cut(strings.TrimPrefix(line.Text, "- "), ":")
		name, value = UnwrapCode(name), UnwrapCode(value)
		if _, duplicate := result.Bindings[name]; !ok || name == "" || duplicate {
			return result, line.Errorf("malformed or duplicate case binding")
		}
		if err := validateCaseKey(fn, result.Bindings, name, line); err != nil {
			return result, err
		}
		if value == "" {
			i++
			if i >= len(body.Lines) || body.Lines[i].Fence == "" {
				return result, line.Errorf("case binding needs a fenced value")
			}
			value = body.Lines[i].Body
		}
		result.Bindings[name] = value
	}
	return result, nil
}

func validateCaseKey(fn *FunctionAST, existing map[string]string, name string, line Line) error {
	if name == "returns" {
		for k := range existing {
			if strings.HasPrefix(k, "returns.") {
				return line.Errorf("cannot mix 'returns' and 'returns.<field>' in the same Case")
			}
		}
		return nil
	}
	if fieldPath, ok := strings.CutPrefix(name, "returns."); ok {
		if _, hasReturns := existing["returns"]; hasReturns {
			return line.Errorf("cannot mix 'returns' and 'returns.<field>' in the same Case")
		}
		if !validFieldPath(fieldPath) {
			return line.Errorf("invalid returns field path %q", name)
		}
		return nil
	}
	if target, ok := strings.CutPrefix(name, "after "); ok {
		target = strings.TrimSpace(target)
		if !validFieldPath(target) {
			return line.Errorf("invalid post-call target %q", name)
		}
		paramName, _, _ := strings.Cut(target, ".")
		if !slices.ContainsFunc(fn.Parameters, func(p ParameterAST) bool { return p.Name == paramName }) {
			return line.Errorf("unknown parameter %q in case binding %q", paramName, name)
		}
	}
	return nil
}

func validFieldPath(path string) bool {
	if path == "" {
		return false
	}
	for _, seg := range strings.Split(path, ".") {
		if !coreIdentifier.MatchString(seg) {
			return false
		}
	}
	return true
}

func coreScenario(fn *FunctionAST, body Section, label string) error {
	suite, err := ParseScenario(body, label)
	if err == nil {
		fn.Scenarios = append(fn.Scenarios, suite.AST())
	}
	return err
}

func coreFuzz(model *DocumentAST, fn *FunctionAST, body Section, header string) error {
	suite, err := ParseFuzz(body, header)
	if err == nil {
		fn.Fuzz = append(fn.Fuzz, suite.AST())
		if suite.Runs == 1 {
			model.singleRunFuzz = append(model.singleRunFuzz, suite)
		}
	}
	return err
}

func coreSimulate(fn *FunctionAST, body Section, header string) error {
	suite, err := ParseSimulation(body, header)
	if err == nil {
		fn.Simulate = append(fn.Simulate, suite.AST())
	}
	return err
}

func simulationSetup(lines []Line) ([]string, []Line, error) {
	given := []string{}
	for i, line := range lines {
		value, ok := strings.CutPrefix(line.Text, "- Given ")
		if !ok {
			return given, lines[i:], nil
		}
		value, ok = Code(value)
		if !ok || strings.TrimSpace(strings.SplitN(value, "=", 2)[0]) == "seed" || !validScenarioStep("Given", value) {
			return nil, nil, line.Errorf("invalid simulation pre-state directive")
		}
		given = append(given, value)
	}
	return given, nil, nil
}

func coreProperties(heading Line, lines []Line, kind string) ([]string, error) {
	if len(lines) == 0 {
		return nil, heading.Errorf("%s must declare a property", kind)
	}
	properties := make([]string, 0, len(lines))
	for _, line := range lines {
		text, bullet := strings.CutPrefix(line.Text, "- ")
		value, code := Code(text)
		if !bullet || !code {
			return nil, line.Errorf("expected a backtick-delimited %s property", kind)
		}
		if err := CheckExpr(line, value, false); err != nil {
			return nil, err
		}
		properties = append(properties, value)
	}
	return properties, nil
}
