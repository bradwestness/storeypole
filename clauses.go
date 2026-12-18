package storeypole

import (
	"regexp"
	"strings"
)

var (
	clausePattern   = regexp.MustCompile("^- (Given|Returns) `([^`]+)`$")
	whenPattern     = regexp.MustCompile("^- When `([^`]+)`, returns `([^`]+)`$")
	paramPattern    = regexp.MustCompile("^- Param `([A-Za-z_][A-Za-z0-9_]*)`: .+$")
	constantPattern = regexp.MustCompile("^- `([A-Za-z_][A-Za-z0-9_]*) = ([^`]+)`$")
)

type contract struct {
	line  int
	given bool
	guard string
	expr  string
}

type specConstant struct {
	raw        string
	normalized string
	line       int
}

func (d *document) policy() (string, map[string]specConstant, error) {
	capability := ""
	seen := make(map[string]bool)
	constants := make(map[string]specConstant)
	for d.peek() == "## Permissions" || d.peek() == "## Limits" || d.peek() == "## Constants" {
		section := d.peek()
		if seen[section] {
			return "", nil, d.errorf("duplicate section %s", section)
		}
		seen[section] = true
		d.next++
		d.skipBlank()
		switch section {
		case "## Constants":
			if err := d.readConstants(constants); err != nil {
				return "", nil, err
			}
			continue
		case "## Permissions":
			switch d.peek() {
			case "- Only: `pure`":
				capability = "pure"
			case "- Only: `alloc`":
				capability = "alloc"
			default:
				return "", nil, d.errorf("unsupported permission directive %q", d.peek())
			}
		case "## Limits":
			if d.peek() != "- Overflow: checked" {
				return "", nil, d.errorf("default overflow mode is checked; unsupported limits directive %q", d.peek())
			}
		}
		d.next++
		d.skipBlank()
	}
	return capability, constants, nil
}

func (d *document) readConstants(constants map[string]specConstant) error {
	if !strings.HasPrefix(d.peek(), "-") {
		return d.errorf("expected a constant declaration")
	}
	for strings.HasPrefix(d.peek(), "-") {
		match := constantPattern.FindStringSubmatch(d.peek())
		if match == nil || reservedSpecName(match[1]) || constants[match[1]].line != 0 {
			return d.errorf("invalid or duplicate constant declaration %q", d.peek())
		}
		value, ok := scalarConstant(match[2])
		if !ok {
			return d.errorf("unsupported constant value %q", match[2])
		}
		constants[match[1]] = specConstant{raw: match[2], normalized: value, line: d.next + 1}
		d.next++
		d.skipBlank()
	}
	return nil
}

func scalarConstant(value string) (string, bool) {
	if value == "true" || value == "false" {
		return value, true
	}
	return goLiteral(value, "int64")
}

func reservedSpecName(name string) bool {
	switch name {
	case "result", "returns", "_", "err", "error", "nil", "true", "false", "not", "and", "or", "implies", "if", "then", "else":
		return true
	default:
		return false
	}
}

func (d *document) contracts(fn function) ([]contract, error) {
	var contracts []contract
	params := make(map[string]bool)
	for _, p := range fn.params {
		params[p.name] = true
	}
	for strings.HasPrefix(d.peek(), "- ") {
		line := d.peek()
		switch {
		case clausePattern.MatchString(line):
			fields := clausePattern.FindStringSubmatch(line)
			contracts = append(contracts, contract{line: d.next + 1, given: fields[1] == "Given", expr: fields[2]})
		case whenPattern.MatchString(line):
			fields := whenPattern.FindStringSubmatch(line)
			contracts = append(contracts, contract{line: d.next + 1, guard: fields[1], expr: fields[2]})
		case paramPattern.MatchString(line):
			name := paramPattern.FindStringSubmatch(line)[1]
			if !params[name] {
				return nil, d.errorf("documentation names unknown or duplicate parameter %q", name)
			}
			delete(params, name)
		default:
			return nil, d.errorf("unsupported or malformed behavior clause %q", line)
		}
		d.next++
		d.skipBlank()
	}
	return contracts, nil
}
