package storeypole

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

type coreLine struct {
	text  string
	line  int
	fence string
	body  string
}

type coreSection struct {
	heading coreLine
	lines   []coreLine
}

var (
	coreTitle     = regexp.MustCompile(`^# [A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)*( [^\s]+)?$`)
	fileReference = regexp.MustCompile(`@file\(\s*"([^"]*)"\s*\)`)
)

// ParseCore parses the portable Core document structure independently of Go binding.
func ParseCore(r io.Reader) ASTReport {
	report := ASTReport{SchemaVersion: "verifiedmark-ast/0.2", Profile: "verifiedmark-core/0.2", Diagnostics: []Diagnostic{}}
	model, err := readCore(r)
	if err != nil {
		d := parseDiagnostic(err)
		d.Severity = "error"
		report.Diagnostics = append(report.Diagnostics, d)
		return report
	}
	report.Passed, report.Spec = true, model
	return report
}

func readCore(r io.Reader) (*DocumentAST, error) {
	input, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(input) || strings.ContainsRune(string(input), '\x00') {
		return nil, fmt.Errorf("line 1: expected UTF-8 text without NUL bytes")
	}
	text := strings.TrimPrefix(string(input), "\ufeff")
	lines, err := coreLines(strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n"))
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 || !coreTitle.MatchString(lines[0].text) {
		return nil, fmt.Errorf("line 1: expected a module title (# name)")
	}
	model := renderDocument(specification{name: strings.TrimPrefix(lines[0].text, "# ")})
	model.Kind, model.Limits.Overflow = "manifest", "unbounded"
	sections, err := coreSections(model, lines[1:])
	if err != nil {
		return nil, err
	}
	return model, readCoreSections(model, sections)
}

func coreLines(raw []string) ([]coreLine, error) {
	var lines []coreLine
	for i := 0; i < len(raw); i++ {
		text := strings.TrimSpace(raw[i])
		if text == "" {
			continue
		}
		line := coreLine{text: text, line: i + 1}
		if marker, info := openCoreFence(text); marker != "" {
			end := coreFenceEnd(raw, i+1, marker)
			if end < 0 {
				return nil, line.errorf("unclosed fenced code block")
			}
			line.text, line.fence, line.body = "", info, strings.Join(raw[i+1:end], "\n")
			i = end
		} else {
			for _, match := range fileReference.FindAllStringSubmatch(text, -1) {
				if !corePath(match[1], false) {
					return nil, line.errorf("unsafe @file fixture path %q", match[1])
				}
			}
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func openCoreFence(text string) (string, string) {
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

func coreFenceEnd(raw []string, start int, marker string) int {
	for i := start; i < len(raw); i++ {
		line := strings.TrimSpace(raw[i])
		if strings.HasPrefix(line, marker) && strings.Trim(line, marker[:1]) == "" {
			return i
		}
	}
	return -1
}

func coreSections(model *DocumentAST, lines []coreLine) ([]coreSection, error) {
	var result []coreSection
	var description []string
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line.text, "# "):
			return nil, line.errorf("duplicate module title")
		case strings.HasPrefix(line.text, "## "):
			result = append(result, coreSection{heading: line})
		case len(result) == 0:
			if strings.HasPrefix(line.text, "#") {
				return nil, line.errorf("expected a top-level section")
			}
			if line.fence == "" {
				description = append(description, line.text)
			}
		default:
			result[len(result)-1].lines = append(result[len(result)-1].lines, line)
		}
	}
	model.Description = strings.Join(description, "\n")
	return result, nil
}

func readCoreSections(model *DocumentAST, sections []coreSection) error {
	seen := make(map[string]bool)
	for _, section := range sections {
		head := strings.TrimSpace(strings.TrimPrefix(section.heading.text, "## "))
		kind, _, _ := strings.Cut(strings.ToLower(head), ":")
		if seen[kind] && kind != "state machine" && kind != "sequence" {
			return section.heading.errorf("duplicate %s section", kind)
		}
		seen[kind] = true
		if err := readCoreSection(model, section, kind, head); err != nil {
			return err
		}
	}
	if model.Kind == "interface" && seen["implements"] {
		return fmt.Errorf("an interface document cannot declare ## Implements")
	}
	if model.Kind != "tests" && seen["expect failure"] {
		return fmt.Errorf("## Expect Failure requires a ## Tests document")
	}
	return nil
}

func readCoreSection(model *DocumentAST, section coreSection, kind, head string) error {
	switch kind {
	case "behavior", "interface", "tests":
		if model.Kind != "manifest" {
			return section.heading.errorf("a document can declare only one of Behavior, Interface, or Tests")
		}
		model.Kind = kind
		return coreFunctions(model, section.lines)
	case "state machine", "sequence", "topology":
		return coreDiagram(model, section, kind, head)
	case "permissions", "limits", "constants", "invariants", "implements", "imports", "bindings", "expect failure":
		return coreDirectives(model, section, kind)
	default:
		return section.heading.errorf("unknown Core section %q", head)
	}
}

func (line coreLine) errorf(format string, args ...any) error {
	return fmt.Errorf("line %d: %s", line.line, fmt.Sprintf(format, args...))
}

func corePath(path string, parents bool) bool {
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

func backtickValue(text string) string {
	return strings.Trim(strings.TrimSpace(text), "`")
}
