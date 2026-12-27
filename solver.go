package storeypole

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type solver struct {
	path    string
	program string
	decls   []string
}

func (s solver) withDecls(extra []string) solver {
	if len(extra) == 0 {
		return s
	}
	combined := make([]string, 0, len(s.decls)+len(extra))
	combined = append(combined, s.decls...)
	combined = append(combined, extra...)
	s.decls = combined
	return s
}

type symbol struct {
	name string
	sort sort
}

func sortName(ty sort) string {
	switch ty {
	case integer, clockInstant, bytePointer:
		return "Int"
	case textSort, bytesSort, readerHandle, readerPointer:
		return "String"
	case floating:
		return "(_ FloatingPoint 11 53)"
	default:
		return "Bool"
	}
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
	for _, decl := range s.decls {
		script += decl + "\n"
	}
	var decodedActual []term
	if len(actual) != 0 {
		variables = append([]symbol(nil), variables...)
		for i, value := range actual {
			name := "actual" + strconv.Itoa(i)
			var proxy term
			script, variables, proxy = actualValue(script, variables, name, value)
			decodedActual = append(decodedActual, proxy)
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
		if err != nil {
			return true, nil, err
		}
		for i, operand := range decodedActual {
			values["actual"+strconv.Itoa(i)] = decodeTerm(operand, values)
		}
		return true, values, nil
	default:
		return false, nil, fmt.Errorf("Z3 could not decide the proof obligation: %s", result)
	}
}

func actualValue(script string, variables []symbol, name string, value term) (string, []symbol, term) {
	if value.record == nil {
		script += fmt.Sprintf("(define-fun %s () %s %s)\n", name, sortName(value.sort), value.code)
		variables = append(variables, symbol{name, value.sort})
		value.code = name
		return script, variables, value
	}
	record := term{record: value.record, sort: recordSort}
	for i, field := range value.fields {
		var proxy term
		script, variables, proxy = actualValue(script, variables, name+"f"+strconv.Itoa(i), field)
		record.fields = append(record.fields, proxy)
	}
	return script, variables, record
}

var modelValue = regexp.MustCompile(`\(([A-Za-z][A-Za-z0-9_]*)\s+(true|false|[0-9]+|\(-\s+[0-9]+\)|"[^"]*")\)`)

func (s solver) witness(ctx context.Context, script string, symbols []symbol) (map[string]any, error) {
	names := make([]string, 0, len(symbols))
	floatSymbols := make(map[string]string)
	for _, variable := range symbols {
		if variable.sort == floating {
			name := variable.name + "Bits"
			// IEEE NaN payloads need not be observable. Use a canonical
			// payload rather than SMT's unspecified fp.to_ieee_bv for NaN.
			bits := app("ite", app("fp.isNaN", variable.name), "#x7ff8000000000000", app("fp.to_ieee_bv", variable.name))
			script += fmt.Sprintf("(define-fun %s () Int %s)\n", name, app("bv2int", bits))
			names = append(names, name)
			floatSymbols[name] = variable.name
			continue
		}
		names = append(names, variable.name)
	}
	out, err := s.run(ctx, script+"(get-value ("+strings.Join(names, " ")+"))\n")
	if err != nil {
		return nil, err
	}
	decoded, err := decodeWitness(out, floatSymbols)
	if err != nil {
		return nil, err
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

func decodeWitness(out string, floatSymbols map[string]string) (map[string]any, error) {
	decoded := make(map[string]any)
	for _, match := range modelValue.FindAllStringSubmatch(out, -1) {
		if name, ok := floatSymbols[match[1]]; ok {
			bits, err := strconv.ParseUint(match[2], 10, 64)
			if err != nil {
				return nil, err
			}
			decoded[name] = reportFloat(math.Float64frombits(bits))
			continue
		}
		value, err := decodeModelValue(match[2])
		if err != nil {
			return nil, err
		}
		decoded[match[1]] = value
	}
	return decoded, nil
}

func decodeModelValue(value string) (any, error) {
	if strings.HasPrefix(value, "\"") {
		return decodeSMTString(value)
	}
	if value == "true" || value == "false" {
		return value == "true", nil
	}
	if inner, ok := strings.CutPrefix(value, "(-"); ok {
		value = "-" + strings.TrimSpace(strings.TrimSuffix(inner, ")"))
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		return n, nil
	}
	if _, ok := syntax.ParseInteger(value); ok {
		return json.Number(value), nil
	}
	return nil, fmt.Errorf("invalid integer witness %q", value)
}
