package storeypole

import (
	"context"
	"fmt"
	"go/token"
	"maps"
	"strconv"
)

type formalInputs struct {
	args    []term
	names   []symbol
	domains []string
}

func inputsFor(fn function) formalInputs {
	var inputs formalInputs
	for i, param := range fn.params {
		name := "a" + strconv.Itoa(i)
		value := specTerm(param.goType, name)
		inputs.args = append(inputs.args, value)
		inputs.names = append(inputs.names, symbol{name, value.sort})
		switch param.goType {
		case "int32":
			inputs.domains = append(inputs.domains, bounded(name, 32))
		case "int64":
			inputs.domains = append(inputs.domains, bounded(name, 64))
		}
	}
	return inputs
}

func specTerm(ty, code string) term {
	switch ty {
	case "bool":
		return term{code: code, sort: boolean}
	case "error":
		return term{code: code, sort: failure}
	default:
		return term{code: code, sort: integer}
	}
}

func contractNames(fn function, args []term) map[string]term {
	names := make(map[string]term, len(fn.constants)+len(args)+2)
	for name, constant := range fn.constants {
		value := constant.normalized
		ty := "int64"
		if value == "true" || value == "false" {
			ty = "bool"
		}
		names[name] = specTerm(ty, integerCode(value))
	}
	for i, param := range fn.params {
		names[param.name] = args[i]
	}
	return names
}

func validateContracts(fn function) error {
	inputs := inputsFor(fn)
	names := contractNames(fn, inputs.args)
	var results []term
	for _, ty := range fn.resultTypes() {
		results = append(results, specTerm(ty, "placeholder"))
	}
	for _, item := range fn.contracts {
		if _, err := compileContract(item, names, results); err != nil {
			return fmt.Errorf("line %d: %w", item.line, err)
		}
	}
	return nil
}

func compileContract(item contract, names map[string]term, results []term) (string, error) {
	if item.given {
		return predicate(item.expr, names)
	}
	guard := "true"
	if item.guard != "" {
		var err error
		guard, err = predicate(item.guard, names)
		if err != nil {
			return "", err
		}
	}
	post := maps.Clone(names)
	post["result"] = results[0]
	if len(results) == 2 {
		post["err"] = results[1]
	}
	claim, err := predicate(item.expr, post)
	return app("=>", guard, claim), err
}

func preconditions(e entry, args []term) ([]string, error) {
	names := contractNames(e.function, args)
	var result []string
	for _, item := range e.contracts {
		if item.given {
			clause, err := predicate(item.expr, names)
			if err != nil {
				return nil, err
			}
			result = append(result, clause)
		}
	}
	return result, nil
}

type proof struct {
	entry
	inputs  formalInputs
	domains string
	givens  []string
	returns []returned
	safe    []obligation
	solver  solver
	proofs  int
}

func newProof(e entry, l lowering, z3 string) (*proof, error) {
	inputs := inputsFor(e.function)
	givens, err := preconditions(e, inputs.args)
	if err != nil {
		return nil, err
	}
	returns, err := l.function(e.impl, inputs.args, "true")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, out := range returns {
		paths = append(paths, out.path)
		if len(out.values) != len(e.resultTypes()) {
			return nil, fmt.Errorf("unsupported return values")
		}
	}
	l.require("true", disjunction(paths...), e.impl.Pos(), "implementation must return on every reachable path")
	return &proof{
		entry: e, inputs: inputs, domains: conjunction(inputs.domains...), givens: givens, returns: returns, safe: l.safety,
		solver: solver{path: z3, program: smtProgram(inputs.args, l.definitions)},
	}, nil
}

func (p *proof) verify(ctx context.Context) *Diagnostic {
	assumptions := conjunction(p.domains, conjunction(p.givens...))
	if len(p.givens) != 0 {
		sat, _, err := p.solver.query(ctx, assumptions, nil, nil)
		if err != nil {
			return p.toolError(err)
		}
		if !sat {
			d := p.diagnostic("proof", p.line, "preconditions admit no inputs")
			return &d
		}
	}
	for _, item := range p.safe {
		query := conjunction(assumptions, item.path, app("not", item.test))
		if d := p.disprove(ctx, query, item.note, p.line, item.pos, nil); d != nil {
			return d
		}
	}
	return p.postconditions(ctx, assumptions)
}

func (p *proof) postconditions(ctx context.Context, assumptions string) *Diagnostic {
	names := contractNames(p.function, p.inputs.args)
	for _, clause := range p.contracts {
		if clause.given {
			continue
		}
		for _, out := range p.returns {
			claim, err := compileContract(clause, names, out.values)
			if err != nil {
				d := p.diagnostic("proof", clause.line, err.Error())
				return &d
			}
			query := conjunction(assumptions, out.path, app("not", claim))
			if d := p.disprove(ctx, query, "postcondition falsified: "+clause.expr, clause.line, token.NoPos, out.values); d != nil {
				return d
			}
		}
	}
	return nil
}

func (p *proof) disprove(ctx context.Context, condition, message string, line int, pos token.Pos, actual []term) *Diagnostic {
	sat, values, err := p.solver.query(ctx, condition, p.inputs.names, actual)
	if err != nil {
		return p.toolError(err)
	}
	if !sat {
		p.proofs++
		return nil
	}
	d := p.diagnostic("proof", line, message)
	if position := p.impl.Prog.Fset.PositionFor(pos, false); position.IsValid() {
		d.File, d.Line = display(position.Filename), position.Line
	}
	d.Witness = &Witness{Kind: "smt", Inputs: p.inputs.decode(values, p.params), Actual: values["actual0"]}
	if len(actual) == 2 {
		d.Witness.Actual = map[string]any{"result": values["actual0"], "error": values["actual1"]}
	}
	return &d
}

func (p *proof) toolError(err error) *Diagnostic {
	d := p.diagnostic("tool", p.line, err.Error())
	return &d
}

func (inputs formalInputs) decode(values map[string]any, params []parameter) map[string]any {
	result := make(map[string]any, len(params))
	for i, param := range params {
		result[param.name] = values[inputs.names[i].name]
	}
	return result
}
