package storeypole

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

const smtPermDecls = `(define-fun-rec vm_byte_count ((s String) (idx Int) (val Int)) Int
  (ite (>= idx (str.len s)) 0
    (+ (ite (= (- (str.to_code (str.at s idx)) 256) val) 1 0)
       (vm_byte_count s (+ idx 1) val))))
(define-fun vm_perm ((x String) (y String)) Bool
  (or (= x y)
      (and (= (str.len x) (str.len y))
           (forall ((v Int))
             (=> (and (<= 0 v) (<= v 255))
                 (= (vm_byte_count x 0 v) (vm_byte_count y 0 v)))))))`

type smtAux struct {
	countID     int
	decls       []string
	axioms      []string
	hasPermDecl bool
}

func (a *smtAux) ensurePerm() {
	if a == nil || a.hasPermDecl {
		return
	}
	a.hasPermDecl = true
	a.decls = append(a.decls, smtPermDecls)
}

func (a *smtAux) addCount(boundVars []string, lo, hi, bodyCode, bodySym string) string {
	if a == nil {
		return "0"
	}
	fnName := "vm_count" + strconv.Itoa(a.countID)
	a.countID++
	hiSym := "vm_hi" + strconv.Itoa(a.countID)

	params := make([]string, 0, len(boundVars)+2)
	recArgs := make([]string, 0, len(boundVars)+2)
	callArgs := make([]string, 0, len(boundVars)+2)
	for _, v := range boundVars {
		params = append(params, "("+v+" Int)")
		recArgs = append(recArgs, v)
		callArgs = append(callArgs, v)
	}
	params = append(params, "("+bodySym+" Int)", "("+hiSym+" Int)")
	recArgs = append(recArgs, app("+", bodySym, "1"), hiSym)
	callArgs = append(callArgs, lo, hi)

	recCall := app(fnName, recArgs...)
	decl := fmt.Sprintf(
		"(define-fun-rec %s (%s) Int (ite (>= %s %s) 0 (+ (ite %s 1 0) %s)))",
		fnName, strings.Join(params, " "), bodySym, hiSym, bodyCode, recCall,
	)
	a.decls = append(a.decls, decl)

	call := app(fnName, callArgs...)
	span := app("ite", app(">", hi, lo), app("-", hi, lo), "0")
	bounds := conjunction(app("<=", lo, bodySym), app("<", bodySym, hi))
	binder := "((" + bodySym + " Int))"
	ax := conjunction(
		app("<=", "0", call),
		app("<=", call, span),
		app("=", app(">", call, "0"), app("exists", binder, conjunction(bounds, bodyCode))),
		app("=", app("=", call, span), app("forall", binder, implication(bounds, bodyCode))),
	)
	if len(boundVars) > 0 {
		outer := make([]string, 0, len(boundVars))
		for _, v := range boundVars {
			outer = append(outer, "("+v+" Int)")
		}
		ax = app("forall", "("+strings.Join(outer, " ")+")", ax)
	}
	a.axioms = append(a.axioms, ax)
	return call
}

func quantifierName(op string, args []*syntax.Expr) (string, error) {
	if len(args) != 4 || args[0].Op != "name" || !syntax.IsIdentifier(args[0].Text) {
		return "", fmt.Errorf("%s requires an identifier, lower bound, upper bound, and predicate", op)
	}
	name := args[0].Text
	switch name {
	case "true", "false", "nil", "result", "err":
		return "", fmt.Errorf("reserved %s identifier %q", op, name)
	}
	return name, nil
}

func (scope contractScope) quantify(op string, args []*syntax.Expr) (contractValue, error) {
	name, err := quantifierName(op, args)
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
		return contractValue{}, fmt.Errorf("%s bounds must be integers", op)
	}
	symbol := "q" + strconv.Itoa(scope.quantifiers)
	scope.quantifiers++
	scope.names = maps.Clone(scope.names)
	scope.names[name] = term{code: symbol, sort: integer}
	outerBound := scope.boundVars
	scope.boundVars = append(slices.Clone(scope.boundVars), symbol)
	body, err := scope.lower(args[3])
	if err != nil {
		return contractValue{}, err
	}
	if body.sort != boolean {
		return contractValue{}, fmt.Errorf("%s body must be Boolean", op)
	}
	bounds := conjunction(app("<=", lower.code, symbol), app("<", symbol, upper.code))
	binder := "((" + symbol + " Int))"
	safe := "true"
	if body.safe != "true" {
		safe = app("forall", binder, implication(bounds, body.safe))
	}
	totalSafe := conjunction(lower.safe, upper.safe, safe)
	switch op {
	case "forall":
		return contractValue{term: term{code: app("forall", binder, implication(bounds, body.code)), sort: boolean}, safe: totalSafe}, nil
	case "exists":
		return contractValue{term: term{code: app("exists", binder, conjunction(bounds, body.code)), sort: boolean}, safe: totalSafe}, nil
	default: // count
		code := scope.aux.addCount(outerBound, lower.code, upper.code, body.code, symbol)
		return contractValue{term: term{code: code, sort: integer}, safe: totalSafe}, nil
	}
}

func (scope contractScope) permutation(args []*syntax.Expr) (contractValue, error) {
	if len(args) != 2 {
		return contractValue{}, fmt.Errorf("permutation(a, b) requires exactly 2 arguments, got %d", len(args))
	}
	left, err := scope.lower(args[0])
	if err != nil {
		return contractValue{}, err
	}
	right, err := scope.lower(args[1])
	if err != nil {
		return contractValue{}, err
	}
	if !isByteSequence(left.sort) || !isByteSequence(right.sort) || left.sort != right.sort {
		return contractValue{}, fmt.Errorf("permutation requires two matching string or bytes arguments")
	}
	scope.aux.ensurePerm()
	return contractValue{
		term: term{code: app("vm_perm", left.code, right.code), sort: boolean},
		safe: conjunction(left.safe, right.safe),
	}, nil
}

func (s concreteScope) quantify(op string, args []*syntax.Expr) (concreteValue, error) {
	name, err := quantifierName(op, args)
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
		return concreteValue{}, fmt.Errorf("%s bounds must fit signed 64-bit integers", op)
	}
	if lo < hi && uint64(hi)-uint64(lo) > 100000 {
		return concreteValue{}, fmt.Errorf("%s exceeds the concrete evaluation budget", op)
	}
	s.names = maps.Clone(s.names)
	if s.names == nil {
		s.names = make(map[string]concreteValue)
	}
	return s.evalQuantifier(op, name, lo, hi, args[3])
}

func (s concreteScope) evalQuantifier(op, name string, lo, hi int64, body *syntax.Expr) (concreteValue, error) {
	var matched int64
	for i := lo; i < hi; i++ {
		if s.run != nil {
			if err := s.run.ctx.Err(); err != nil {
				return concreteValue{}, err
			}
		}
		s.names[name] = concreteInt(i, 0)
		ok, err := s.boolean(body)
		if err != nil {
			return concreteValue{}, err
		}
		if op == "forall" && !ok {
			return concreteBool(false), nil
		}
		if op == "exists" && ok {
			return concreteBool(true), nil
		}
		if ok {
			matched++
		}
	}
	switch op {
	case "forall":
		return concreteBool(true), nil
	case "exists":
		return concreteBool(false), nil
	default:
		return concreteInt(matched, 0), nil
	}
}

func (s concreteScope) permutation(args []*syntax.Expr) (concreteValue, error) {
	if len(args) != 2 {
		return concreteValue{}, fmt.Errorf("permutation(a, b) requires exactly 2 arguments, got %d", len(args))
	}
	vals, err := s.arguments(args)
	if err != nil {
		return concreteValue{}, err
	}
	return concretePermutation(vals[0], vals[1])
}

func concretePermutation(a, b concreteValue) (concreteValue, error) {
	if left, ok := a.data.([]concreteValue); ok {
		right, ok := b.data.([]concreteValue)
		if !ok {
			return concreteValue{}, fmt.Errorf("permutation requires matching collection types")
		}
		return concreteBool(sameMultiset(left, right)), nil
	}
	leftBytes, okL := concreteSeqBytes(a.data)
	rightBytes, okR := concreteSeqBytes(b.data)
	if !okL || !okR {
		return concreteValue{}, fmt.Errorf("permutation requires string, bytes, or list arguments")
	}
	if len(leftBytes) != len(rightBytes) {
		return concreteBool(false), nil
	}
	var countsA, countsB [256]int
	for i := range len(leftBytes) {
		countsA[leftBytes[i]]++
		countsB[rightBytes[i]]++
	}
	return concreteBool(countsA == countsB), nil
}

func concreteSeqBytes(data any) ([]byte, bool) {
	switch v := data.(type) {
	case []byte:
		return v, true
	case string:
		return []byte(v), true
	default:
		return nil, false
	}
}

func sameMultiset(a, b []concreteValue) bool {
	if len(a) != len(b) {
		return false
	}
	used := make([]bool, len(b))
	for _, x := range a {
		found := false
		for j, y := range b {
			if !used[j] && concreteEqual(x, y) {
				used[j] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
