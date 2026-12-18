package storeypole

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

func (fn function) specTerm(ty, code string) term {
	if record := fn.records[strings.TrimPrefix(ty, "*")]; record != nil {
		return record.input(code)
	}
	if enum := fn.enums[ty]; enum != nil {
		return term{code: code, sort: integer, bits: enum.bits, enum: enum}
	}
	return specTerm(ty, code)
}

func specTerm(ty, code string) term {
	switch ty {
	case "bool":
		return term{code: code, sort: boolean}
	case "error":
		return term{code: code, sort: failure}
	case "string":
		return term{code: code, sort: textSort}
	case "[]byte":
		return term{code: code, sort: bytesSort}
	case "float64":
		return term{code: code, sort: floating}
	case "int32":
		return term{code: code, sort: integer, bits: 32}
	default:
		return term{code: code, sort: integer, bits: 64}
	}
}

func contractNames(fn function, args []term) map[string]term {
	names := make(map[string]term, len(fn.constants)+len(args)+2)
	for _, enum := range fn.enums {
		for _, member := range enum.members {
			value := fn.specTerm(enum.name, enumCode(member.value))
			names[member.name], names[enum.name+"."+member.name] = value, value
		}
	}
	for name, constant := range fn.constants {
		value := constant.normalized
		if text, err := strconv.Unquote(value); err == nil && strings.HasPrefix(value, "\"") {
			names[name] = specTerm("string", smtBytes(text))
			continue
		}
		if decimal, ok := parseFloatLiteral(constant.raw); ok && strings.ContainsAny(constant.raw, ".eE") {
			names[name] = specTerm("float64", fpCode(decimal))
			continue
		}
		ty := "int64"
		if value == "true" || value == "false" {
			ty = "bool"
		}
		item := specTerm(ty, integerCode(value))
		item.bits = 0 // Constants, like literals, take their width from the other operand.
		names[name] = item
	}
	for i, param := range fn.params {
		value := args[i]
		value.enum = fn.enums[param.goType]
		names[param.name] = value
	}
	return names
}

func validateDraftContracts(fn function) error {
	if !fn.hasNamedTypes() {
		return validateContracts(fn)
	}
	for _, item := range fn.contracts {
		line := syntax.Line{Number: item.line}
		if item.guard != "" {
			if err := syntax.CheckExpr(line, item.guard, true); err != nil {
				return err
			}
		}
		if err := syntax.CheckExpr(line, item.expr, item.given); err != nil {
			return err
		}
	}
	return nil
}

func validateContracts(fn function) error {
	params := make([]term, 0, len(fn.params))
	for _, param := range fn.params {
		params = append(params, fn.specTerm(param.goType, "placeholder"))
	}
	scope := contractScope{names: contractNames(fn, params), overflow: fn.overflow}
	var results []term
	for _, ty := range fn.resultTypes() {
		results = append(results, fn.specTerm(ty, "placeholder"))
	}
	for _, item := range fn.contracts {
		if item.given {
			if _, err := scope.predicate(item.expr); err != nil {
				return fmt.Errorf("line %d: %w", item.line, err)
			}
			continue
		}
		if _, err := compileContract(item, scope, results); err != nil {
			return fmt.Errorf("line %d: %w", item.line, err)
		}
	}
	return nil
}

func compileContract(item contract, scope contractScope, results []term) (string, error) {
	guard := predicateTerm{claim: "true", safe: "true"}
	if item.guard != "" {
		var err error
		guard, err = scope.predicate(item.guard)
		if err != nil {
			return "", err
		}
	}
	post := maps.Clone(scope.names)
	for name, value := range scope.current {
		post[name] = value
	}
	if len(results) != 0 {
		post["result"] = results[0]
	}
	if len(results) == 2 {
		post["err"] = results[1]
	}
	scope.old = scope.names
	scope.names = post
	body, err := scope.predicate(item.expr)
	return conjunction(guard.safe, implication(guard.claim, conjunction(body.safe, body.claim))), err
}
