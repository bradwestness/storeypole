package storeypole

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type solver struct {
	path    string
	program string
}

type symbol struct {
	name string
	sort sort
}

func sortName(ty sort) string {
	if ty == integer {
		return "Int"
	}
	return "Bool"
}

func smtProgram(args []term, definitions []definition) string {
	var script strings.Builder
	script.WriteString("(set-option :produce-models true)\n(set-option :timeout 5000)\n")
	for _, arg := range args {
		fmt.Fprintf(&script, "(declare-const %s %s)\n", arg.code, sortName(arg.sort))
	}
	for _, value := range definitions {
		fmt.Fprintf(&script, "(define-fun %s () %s %s)\n", value.name, sortName(value.term.sort), value.term.code)
	}
	return script.String()
}

func (s solver) run(ctx context.Context, script string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.path, "-in", "-smt2")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("run Z3: %w", ctx.Err())
		}
		return "", fmt.Errorf("run Z3: %w %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// query uses a second, isolated query only when a witness is requested after SAT.
func (s solver) query(ctx context.Context, condition string, variables []symbol, actual []term) (bool, map[string]any, error) {
	script := s.program
	if len(actual) != 0 {
		variables = append([]symbol(nil), variables...)
		for i, value := range actual {
			name := "actual" + strconv.Itoa(i)
			script += fmt.Sprintf("(define-fun %s () %s %s)\n", name, sortName(value.sort), value.code)
			variables = append(variables, symbol{name, value.sort})
		}
	}
	script += "(assert " + condition + ")\n(check-sat)\n"
	result, err := s.run(ctx, script)
	if err != nil {
		return false, nil, err
	}
	switch result {
	case "unsat":
		return false, nil, nil
	case "sat":
		if len(variables) == 0 {
			return true, map[string]any{}, nil
		}
		values, err := s.witness(ctx, script, variables)
		return true, values, err
	default:
		return false, nil, fmt.Errorf("Z3 could not decide the proof obligation: %s", result)
	}
}

var modelValue = regexp.MustCompile(`\(([A-Za-z][A-Za-z0-9_]*)\s+(true|false|[0-9]+|\(-\s+[0-9]+\))\)`)

func (s solver) witness(ctx context.Context, script string, symbols []symbol) (map[string]any, error) {
	names := make([]string, 0, len(symbols))
	for _, variable := range symbols {
		names = append(names, variable.name)
	}
	out, err := s.run(ctx, script+"(get-value ("+strings.Join(names, " ")+"))\n")
	if err != nil {
		return nil, err
	}
	decoded := make(map[string]any)
	for _, match := range modelValue.FindAllStringSubmatch(out, -1) {
		value, err := decodeModelValue(match[2])
		if err != nil {
			return nil, err
		}
		decoded[match[1]] = value
	}
	for _, variable := range symbols {
		value, ok := decoded[variable.name]
		if !ok {
			return nil, fmt.Errorf("Z3 omitted witness value for %s", variable.name)
		}
		if variable.sort == failure {
			if present, ok := value.(bool); !ok {
				return nil, fmt.Errorf("Z3 returned a malformed error witness for %s", variable.name)
			} else if present {
				decoded[variable.name] = "non_nil"
			} else {
				decoded[variable.name] = nil
			}
		}
	}
	return decoded, nil
}

func decodeModelValue(value string) (any, error) {
	if value == "true" || value == "false" {
		return value == "true", nil
	}
	if inner, ok := strings.CutPrefix(value, "(-"); ok {
		value = "-" + strings.TrimSpace(strings.TrimSuffix(inner, ")"))
	}
	return strconv.ParseInt(value, 10, 64)
}
