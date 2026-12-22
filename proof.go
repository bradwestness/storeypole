package storeypole

import (
	"context"
	"fmt"
	"go/token"
	"slices"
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
		value := fn.specTerm(param.goType, name)
		inputs.args = append(inputs.args, value)
		inputs.add(value)
	}
	return inputs
}

func (inputs *formalInputs) add(value term) {
	if value.record != nil {
		for _, field := range value.fields {
			inputs.add(field)
		}
		return
	}
	inputs.names = append(inputs.names, symbol{value.code, value.sort})
	if value.enum != nil {
		inputs.domains = append(inputs.domains, value.enum.domain(value.code))
	} else if isByteSequence(value.sort) {
		inputs.domains = append(inputs.domains, stringDomain(value.code))
	} else if value.sort == integer && value.bits > 0 {
		inputs.domains = append(inputs.domains, bounded(value.code, value.bits))
	}
}

type precondition struct {
	predicateTerm
	line int
}

func preconditions(e entry, args []term) ([]precondition, error) {
	return preconditionsWithAux(e, args, nil)
}

func preconditionsWithAux(e entry, args []term, aux *smtAux) ([]precondition, error) {
	scope := contractScope{names: contractNames(e.function, args), overflow: e.overflow, aux: aux}
	var result []precondition
	for _, item := range e.contracts {
		if item.given {
			clause, err := scope.predicate(item.expr)
			if err != nil {
				return nil, err
			}
			result = append(result, precondition{predicateTerm: clause, line: item.line})
		}
	}
	return result, nil
}

type proof struct {
	aliases aliasPlan
	entry
	inputs       formalInputs
	domains      string
	recordGivens []string
	givens       []precondition
	returns      []returned
	safe         []obligation
	solver       solver
	aux          *smtAux
	obligations  int
	proofs       int
	instructions int
}

func newProof(e entry, l lowering, z3 string) (*proof, error) {
	l.overflow = e.overflow
	inputs := inputsFor(e.function)
	var recordGivens []string
	for _, arg := range inputs.args {
		claims, err := recordConditions(arg)
		if err != nil {
			return nil, err
		}
		recordGivens = append(recordGivens, claims...)
	}
	givens, err := preconditionsWithAux(e, inputs.args, &l.smtAux)
	if err != nil {
		return nil, err
	}
	returns, aliases, err := verificationPaths(e, inputs.args, &l)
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
	if len(returns) == 0 && hasPostconditions(e.contracts) {
		l.require("true", "false", e.impl.Pos(), "implementation has no normal return path to satisfy postconditions")
	} else {
		for _, p := range l.panics {
			if p.isConst && e.expectedFaults[p.fault] {
				paths = append(paths, p.path)
			}
		}
		l.require("true", disjunction(paths...), e.impl.Pos(), "implementation must return on every reachable path")
	}
	domainTerms := append(append(inputs.domains, l.environment...), l.smtAux.axioms...)
	return &proof{
		aliases: aliases, recordGivens: recordGivens, instructions: l.steps, entry: e, inputs: inputs, domains: conjunction(domainTerms...), givens: givens, returns: returns, safe: l.safety, aux: &l.smtAux,
		solver: solver{path: z3, program: smtProgram(append(flattenInputs(inputs.args), l.external...), l.definitions), decls: slices.Clone(l.smtAux.decls)},
	}, nil
}

func (p *proof) verify(ctx context.Context) *Diagnostic {
	initial := conjunction(p.domains, conjunction(p.recordGivens...))
	assumptions := initial
	var known []string
	for _, given := range p.givens {
		if given.safe != "true" {
			query := conjunction(assumptions, app("not", given.safe))
			if d := p.disprove(ctx, query, "precondition expression is undefined", given.line, token.NoPos, nil); d != nil {
				return d
			}
		}
		known = append(known, given.claim)
		assumptions = conjunction(initial, conjunction(known...))
	}
	if len(p.givens) != 0 || len(p.recordGivens) != 0 {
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
	if d := p.postconditions(ctx, assumptions); d != nil {
		return d
	}
	if p.proofs != p.obligations {
		d := p.diagnostic("proof", p.line, fmt.Sprintf("full-count invariant violated: proved %d of %d obligations", p.proofs, p.obligations))
		return &d
	}
	return nil
}

func (p *proof) postconditions(ctx context.Context, assumptions string) *Diagnostic {
	scope := contractScope{names: contractNames(p.function, p.inputs.args), overflow: p.overflow}
	for _, clause := range p.contracts {
		if clause.given {
			continue
		}
		for _, out := range p.returns {
			values := slices.Clone(out.values)
			if len(values) != 0 {
				values[0].enum = p.enums[p.result]
			}
			postAux := &smtAux{countID: p.aux.countID, hasPermDecl: p.aux.hasPermDecl}
			scope.aux = postAux
			scope.current = currentParameterValues(p.entry, out.memory)
			claim, err := compileContract(clause, scope, values)
			if err != nil {
				d := p.diagnostic("proof", clause.line, err.Error())
				return &d
			}
			query := conjunction(assumptions, conjunction(postAux.axioms...), out.path, app("not", claim))
			if d := p.disproveWithDecls(ctx, postAux.decls, query, "postcondition falsified: "+clause.expr, clause.line, token.NoPos, out.values); d != nil {
				return d
			}
		}
	}
	return nil
}

func (p *proof) disprove(ctx context.Context, condition, message string, line int, pos token.Pos, actual []term) *Diagnostic {
	return p.disproveWithDecls(ctx, nil, condition, message, line, pos, actual)
}

func (p *proof) disproveWithDecls(ctx context.Context, extraDecls []string, condition, message string, line int, pos token.Pos, actual []term) *Diagnostic {
	p.obligations++
	sat, values, err := p.solver.withDecls(extraDecls).query(ctx, condition, p.aliases.witness(p.inputs.names), actual)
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
	d.Witness = &Witness{Kind: "smt", Inputs: p.inputs.decode(values, p.params), Aliases: p.aliases.aliases(values, p.params), Actual: values["actual0"]}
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
		result[param.name] = decodeTerm(inputs.args[i], values)
	}
	return result
}

func flattenInputs(values []term) []term {
	var output []term
	for _, value := range values {
		if value.record == nil {
			output = append(output, value)
		} else {
			output = append(output, flattenInputs(value.fields)...)
		}
	}
	return output
}

func decodeTerm(operand term, values map[string]any) any {
	if operand.record != nil {
		record := make(map[string]any, len(operand.fields))
		for i, field := range operand.record.fields {
			record[field.name] = decodeTerm(operand.fields[i], values)
		}
		return record
	}
	value := values[operand.code]
	if operand.enum != nil {
		if n, ok := value.(int64); ok && operand.enum.nameOf(n) != "" {
			return operand.enum.nameOf(n)
		}
	}
	return value
}
