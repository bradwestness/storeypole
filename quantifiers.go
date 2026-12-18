package storeypole

import (
	"fmt"
	"maps"
	"strconv"

	"github.com/bradwestness/storeypole/internal/syntax"
)

func quantifierName(args []*syntax.Expr) (string, error) {
	if len(args) != 4 || args[0].Op != "name" || !syntax.IsIdentifier(args[0].Text) {
		return "", fmt.Errorf("forall requires an identifier, lower bound, upper bound, and predicate")
	}
	name := args[0].Text
	switch name {
	case "true", "false", "nil", "result", "err":
		return "", fmt.Errorf("reserved forall identifier %q", name)
	}
	return name, nil
}

func (scope contractScope) quantify(args []*syntax.Expr) (contractValue, error) {
	name, err := quantifierName(args)
	if err != nil {
		return contractValue{}, err
	}
	lower, err := scope.lower(args[1])
	if err != nil {
		return contractValue{}, err
	}
	upper, err := scope.lower(args[2])
	if err != nil {
		return contractValue{}, err
	}
	if lower.sort != integer || upper.sort != integer || lower.enum != nil || upper.enum != nil {
		return contractValue{}, fmt.Errorf("forall bounds must be integers")
	}
	symbol := "q" + strconv.Itoa(scope.quantifiers)
	scope.quantifiers++
	scope.names = maps.Clone(scope.names)
	scope.names[name] = term{code: symbol, sort: integer}
	body, err := scope.lower(args[3])
	if err != nil {
		return contractValue{}, err
	}
	if body.sort != boolean {
		return contractValue{}, fmt.Errorf("forall body must be Boolean")
	}
	bounds := conjunction(app("<=", lower.code, symbol), app("<", symbol, upper.code))
	binder := "((" + symbol + " Int))"
	claim := app("forall", binder, implication(bounds, body.code))
	safe := "true"
	if body.safe != "true" {
		safe = app("forall", binder, implication(bounds, body.safe))
	}
	return contractValue{term: term{code: claim, sort: boolean}, safe: conjunction(lower.safe, upper.safe, safe)}, nil
}

func (s concreteScope) quantify(args []*syntax.Expr) (concreteValue, error) {
	name, err := quantifierName(args)
	if err != nil {
		return concreteValue{}, err
	}
	bounds, err := s.arguments(args[1:3])
	if err != nil {
		return concreteValue{}, err
	}
	lo, loOK := concreteInt64(bounds[0])
	hi, hiOK := concreteInt64(bounds[1])
	if !loOK || !hiOK {
		return concreteValue{}, fmt.Errorf("forall bounds must fit signed 64-bit integers")
	}
	if lo < hi && uint64(hi)-uint64(lo) > 100000 {
		return concreteValue{}, fmt.Errorf("forall exceeds the concrete evaluation budget")
	}
	s.names = maps.Clone(s.names)
	if s.names == nil {
		s.names = make(map[string]concreteValue)
	}
	for i := lo; i < hi; i++ {
		if s.run != nil {
			if err := s.run.ctx.Err(); err != nil {
				return concreteValue{}, err
			}
		}
		s.names[name] = concreteInt(i, 0)
		ok, err := s.boolean(args[3])
		if err != nil || !ok {
			return concreteBool(false), err
		}
	}
	return concreteBool(true), nil
}
