package storeypole

import (
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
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

type overflowMode string

const (
	checkedOverflow   overflowMode = "checked"
	bitVectorOverflow overflowMode = "bv"
)

type goPolicy struct {
	permissions      PermissionAST
	line             int
	overflow         overflowMode
	limitsLine       int
	instructions     int
	instructionsLine int
}

func (p goPolicy) arithmetic() overflowMode {
	if p.overflow == "" {
		return checkedOverflow
	}
	return p.overflow
}

func (d *document) policy() (goPolicy, map[string]specConstant, error) {
	policy := goPolicy{permissions: emptyPermissions()}
	seen := make(map[string]bool)
	constants := make(map[string]specConstant)
	for d.peek() == "## Permissions" || d.peek() == "## Limits" || d.peek() == "## Constants" {
		section := d.peek()
		if seen[section] {
			return policy, nil, d.errorf("duplicate section %s", section)
		}
		seen[section] = true
		d.next++
		d.skipBlank()
		var err error
		switch section {
		case "## Constants":
			err = d.readConstants(constants)
		case "## Permissions":
			err = d.readPermissions(&policy)
		case "## Limits":
			err = d.readGoLimits(&policy)
		}
		if err != nil {
			return policy, nil, err
		}
	}
	return policy, constants, nil
}

func (d *document) readPermissions(policy *goPolicy) error {
	policy.line = d.next + 1
	if !strings.HasPrefix(d.peek(), "- ") {
		return d.errorf("expected a permission directive")
	}
	for strings.HasPrefix(d.peek(), "- ") {
		line := syntax.Line{Text: d.peek(), Number: d.next + 1}
		if err := syntax.ReadPermission((*syntax.PermissionAST)(&policy.permissions), line); err != nil {
			return err
		}
		d.next++
		d.skipBlank()
	}
	return nil
}

func (d *document) readConstants(constants map[string]specConstant) error {
	if !strings.HasPrefix(d.peek(), "-") {
		return d.errorf("expected a constant declaration")
	}
	for strings.HasPrefix(d.peek(), "-") {
		match := syntax.MatchConstant(d.peek())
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
	if strings.HasPrefix(value, "\"") || strings.HasPrefix(value, "'") {
		return goLiteral(value, "string")
	}
	if integer, ok := goLiteral(value, "int64"); ok {
		return integer, true
	}
	if decimal, ok := parseFloatLiteral(value); ok && strings.ContainsAny(value, ".eE") {
		return strconv.FormatFloat(decimal, 'g', -1, 64), true
	}
	return "", false
}

func reservedSpecName(name string) bool {
	switch name {
	case "result", "returns", "_", "err", "error", "nil", "true", "false", "not", "and", "or", "implies", "if", "then", "else":
		return true
	default:
		return false
	}
}

func (d *document) contracts(fn *function, kind string) ([]contract, error) {
	var contracts []contract
	params := make(map[string]bool)
	for _, p := range fn.params {
		params[p.name] = true
	}
	for strings.HasPrefix(d.peek(), "- ") {
		if err := d.contractLine(fn, kind, params, &contracts); err != nil {
			return nil, err
		}
		d.next++
		d.skipBlank()
	}
	return contracts, nil
}

func (d *document) contractLine(fn *function, kind string, params map[string]bool, contracts *[]contract) error {
	line := d.peek()
	if reason, matched, err := syntax.ParseUnchecked(line); matched {
		return d.applyUnchecked(fn, kind, reason, err)
	}
	if fields := syntax.MatchClause(line); fields != nil {
		*contracts = append(*contracts, contract{line: d.next + 1, given: fields[1] == "Given", expr: fields[2]})
		return nil
	}
	if fields := syntax.MatchWhen(line); fields != nil {
		*contracts = append(*contracts, contract{line: d.next + 1, guard: fields[1], expr: fields[2]})
		return nil
	}
	if fields := syntax.MatchParamDoc(line); fields != nil {
		name := fields[1]
		if !params[name] {
			return d.errorf("documentation names unknown or duplicate parameter %q", name)
		}
		_, description, _ := strings.Cut(line, ":")
		fn.parameterDocs[name] = strings.TrimSpace(description)
		delete(params, name)
		return nil
	}
	return d.errorf("unsupported or malformed behavior clause %q", line)
}

func (d *document) applyUnchecked(fn *function, kind, reason string, err error) error {
	if err != nil {
		return d.errorf("%v", err)
	}
	if kind != "behavior" {
		return d.errorf("'- Unchecked:' is only valid on ## Behavior exports")
	}
	if fn.uncheckedReason != "" {
		return d.errorf("duplicate '- Unchecked:' directive on %q", fn.name)
	}
	fn.uncheckedReason = reason
	return nil
}
