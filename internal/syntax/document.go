// Package syntax parses portable VerifiedMark Core documents and expressions.
package syntax

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Line struct {
	Text   string
	Number int
	Fence  string
	Body   string
}

type Section struct {
	Heading Line
	Lines   []Line
}

var (
	coreTitle     = regexp.MustCompile(`^# [A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)*( [^\s]+)?$`)
	fileReference = regexp.MustCompile(`@file\(\s*("(?:[^"\\]|\\.)*")\s*\)`)
)

func Parse(r io.Reader) (*DocumentAST, error) {
	input, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(input) || strings.ContainsRune(string(input), '\x00') {
		return nil, fmt.Errorf("line 1: expected UTF-8 text without NUL bytes")
	}
	text := strings.TrimPrefix(string(input), "\ufeff")
	lines, err := ReadLines(strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), 0)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 || !coreTitle.MatchString(lines[0].Text) {
		return nil, fmt.Errorf("line 1: expected a module title (# name)")
	}
	model := newDocument(strings.TrimPrefix(lines[0].Text, "# "))
	sections, err := coreSections(model, lines[1:])
	if err != nil {
		return nil, err
	}
	return model, readCoreSections(model, sections)
}

func ReadLines(raw []string, offset int) ([]Line, error) {
	var lines []Line
	for i := 0; i < len(raw); i++ {
		text := strings.TrimSpace(raw[i])
		if text == "" {
			continue
		}
		line := Line{Text: text, Number: offset + i + 1}
		if marker, info := OpenFence(text); marker != "" {
			end := FenceEnd(raw, i+1, marker)
			if end < 0 {
				return nil, line.Errorf("unclosed fenced code block")
			}
			line.Text, line.Fence, line.Body = "", info, strings.Join(raw[i+1:end], "\n")
			i = end
		} else {
			for _, match := range fileReference.FindAllStringSubmatch(text, -1) {
				name, ok := DecodeString(match[1])
				if !ok || !SafePath(name, false) {
					return nil, line.Errorf("unsafe @file fixture path %q", match[1])
				}
			}
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func OpenFence(text string) (string, string) {
	if !strings.HasPrefix(text, "```") && !strings.HasPrefix(text, "~~~") {
		return "", ""
	}
	marker := text[:len(text)-len(strings.TrimLeft(text, text[:1]))]
	info := strings.Fields(text[len(marker):])
	if len(info) == 0 {
		return marker, "text"
	}
	return marker, strings.ToLower(info[0])
}

func FenceEnd(raw []string, start int, marker string) int {
	for i := start; i < len(raw); i++ {
		line := strings.TrimSpace(raw[i])
		if strings.HasPrefix(line, marker) && strings.Trim(line, marker[:1]) == "" {
			return i
		}
	}
	return -1
}

func coreSections(model *DocumentAST, lines []Line) ([]Section, error) {
	var result []Section
	var description []string
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line.Text, "# "):
			return nil, line.Errorf("duplicate module title")
		case strings.HasPrefix(line.Text, "## "):
			result = append(result, Section{Heading: line})
		case len(result) == 0:
			if strings.HasPrefix(line.Text, "#") {
				return nil, line.Errorf("expected a top-level section")
			}
			if line.Fence == "" {
				description = append(description, line.Text)
			}
		default:
			result[len(result)-1].Lines = append(result[len(result)-1].Lines, line)
		}
	}
	model.Description = strings.Join(description, "\n")
	return result, nil
}

func readCoreSections(model *DocumentAST, sections []Section) error {
	seen := make(map[string]bool)
	for _, section := range sections {
		head := strings.TrimSpace(strings.TrimPrefix(section.Heading.Text, "## "))
		kind, _, labeled := strings.Cut(strings.ToLower(head), ":")
		if labeled && kind != "sequence" {
			return section.Heading.Errorf("only Sequence accepts a heading label")
		}
		if seen[kind] && kind != "state machine" && kind != "sequence" {
			return section.Heading.Errorf("duplicate %s section", kind)
		}
		seen[kind] = true
		if err := readCoreSection(model, section, kind, head); err != nil {
			return err
		}
	}
	for _, section := range sections {
		switch strings.ToLower(section.Heading.Text) {
		case "## implements":
			if model.Kind != "behavior" {
				return section.Heading.Errorf("## Implements requires a ## Behavior document")
			}
		case "## expect failure":
			if model.Kind != "tests" && model.Kind != "behavior" {
				return section.Heading.Errorf("## Expect Failure requires a ## Behavior or ## Tests document")
			}
		}
	}
	if err := checkCoreSingleRunFuzz(model); err != nil {
		return err
	}
	return checkCoreBehaviorStrength(model)
}

func checkCoreBehaviorStrength(model *DocumentAST) error {
	if model.Kind != "behavior" {
		return nil
	}
	hasDiagram := len(model.StateMachines) > 0 || len(model.Sequences) > 0
	constants := make(map[string]string, len(model.Constants))
	for _, c := range model.Constants {
		constants[c.Name] = c.Raw
	}
	for _, fn := range model.Functions {
		if err := checkCoreFunctionStrength(fn, hasDiagram, constants); err != nil {
			return err
		}
	}
	return nil
}

func checkCoreFunctionStrength(fn FunctionAST, hasDiagram bool, constants map[string]string) error {
	if fn.UncheckedReason != "" {
		return nil
	}
	hasPost := hasCorePostcondition(fn.Contracts)
	hasExamples := coreHasExamples(fn)
	hasWorkloads := coreHasWorkloads(fn)
	if !hasPost && !hasExamples && !hasWorkloads && !hasDiagram {
		return (Line{Number: fn.Line}).Errorf("Behavior export %q has no postcondition, executable check, or '- Unchecked: `<reason>`' justification", fn.Name)
	}
	if isCoreBoolReturn(fn.Return) && !hasPost && !hasWorkloads && !hasDiagram && hasExamples {
		return checkCoreBalancedBool(fn, constants)
	}
	return nil
}

func coreHasExamples(fn FunctionAST) bool {
	return (fn.Examples != nil && len(fn.Examples.Rows) > 0) || len(fn.Cases) > 0
}

func coreHasWorkloads(fn FunctionAST) bool {
	return len(fn.Scenarios) > 0 || len(fn.Fuzz) > 0 || len(fn.Simulate) > 0
}

func isCoreBoolReturn(ret string) bool {
	low := strings.ToLower(strings.TrimSpace(ret))
	return low == "bool" || low == "boolean"
}

func hasCorePostcondition(contracts []ContractAST) bool {
	for _, c := range contracts {
		if c.Kind == "returns" || c.Kind == "when_returns" {
			return true
		}
	}
	return false
}

func checkCoreBalancedBool(fn FunctionAST, constants map[string]string) error {
	outcomes := make(map[string]bool)
	record := func(raw string) {
		val := strings.ToLower(UnwrapCode(raw))
		if resolved, ok := constants[strings.TrimSpace(UnwrapCode(raw))]; ok {
			val = strings.ToLower(strings.TrimSpace(resolved))
		}
		if val == "true" || val == "false" {
			outcomes[val] = true
		}
	}
	collectCoreTableReturns(fn.Examples, record)
	for _, c := range fn.Cases {
		if val, ok := c.Bindings["returns"]; ok {
			record(val)
		}
	}
	if len(outcomes) == 0 || (outcomes["true"] && outcomes["false"]) {
		return nil
	}
	missing := "false"
	if !outcomes["true"] {
		missing = "true"
	}
	return (Line{Number: fn.Line}).Errorf("bool export %q verified by concrete examples only must cover both 'true' and 'false' outcomes (missing %q)", fn.Name, missing)
}

func collectCoreTableReturns(examples *ExampleAST, record func(string)) {
	if examples == nil {
		return
	}
	retCol := -1
	for i, hdr := range examples.Headers {
		if strings.EqualFold(UnwrapCode(hdr), "returns") {
			retCol = i
			break
		}
	}
	if retCol < 0 {
		return
	}
	for _, row := range examples.Rows {
		if retCol < len(row) {
			record(row[retCol])
		}
	}
}

func checkCoreSingleRunFuzz(model *DocumentAST) error {
	if len(model.singleRunFuzz) == 0 {
		return nil
	}
	constants := make(map[string]string, len(model.Constants))
	for _, c := range model.Constants {
		constants[c.Name] = c.Raw
	}
	for _, suite := range model.singleRunFuzz {
		if err := CheckSingleRunFuzz(suite, constants); err != nil {
			return err
		}
	}
	return nil
}

func readCoreSection(model *DocumentAST, section Section, kind, head string) error {
	switch kind {
	case "behavior", "interface", "tests":
		if model.Kind != "manifest" {
			return section.Heading.Errorf("a document can declare only one of Behavior, Interface, or Tests")
		}
		model.Kind = kind
		return coreFunctions(model, section.Lines)
	case "state machine", "sequence", "topology":
		return ReadDiagram(model, section, kind, head)
	case "permissions", "limits", "constants", "invariants", "implements", "imports", "bindings", "expect failure":
		return ReadDirectives(model, section, kind)
	default:
		return section.Heading.Errorf("unknown Core section %q", head)
	}
}

func (line Line) Errorf(format string, args ...any) error {
	return fmt.Errorf("line %d: %s", line.Number, fmt.Sprintf(format, args...))
}

func SafePath(path string, parents bool) bool {
	if path == "" || strings.TrimSpace(path) != path || strings.Contains(path, ":") || strings.HasPrefix(path, "/") || strings.HasPrefix(path, "\\") {
		return false
	}
	for _, c := range path {
		if c < 32 || c == 127 {
			return false
		}
	}
	for _, segment := range strings.Split(strings.ReplaceAll(path, "\\", "/"), "/") {
		if segment == ".." && !parents {
			return false
		}
	}
	return true
}

func UnwrapCode(text string) string {
	return strings.Trim(strings.TrimSpace(text), "`")
}

func Code(text string) (string, bool) {
	value, ok := strings.CutPrefix(strings.TrimSpace(text), "`")
	if !ok {
		return "", false
	}
	value, ok = strings.CutSuffix(value, "`")
	return value, ok && strings.TrimSpace(value) != "" && !strings.ContainsRune(value, '`')
}

// FileReference recognizes a complete file fixture reference and decodes its path.
// An invalid escape produces an empty path so callers can report it as unsafe.
func FileReference(text string) (string, bool) {
	match := fileReference.FindStringSubmatch(text)
	if match == nil || match[0] != text {
		return "", false
	}
	name, _ := DecodeString(match[1])
	return name, true
}
