package storeypole

import (
	"context"
	"fmt"
)

func (p *proof) example(ctx context.Context, row example) *Diagnostic {
	var assertions []string
	for i, param := range p.params {
		assertions = append(assertions, app("=", p.inputs.args[i].code, exampleValue(param.goType, row.values[i])))
	}
	var matching []string
	for _, path := range p.returns {
		tests := []string{path.path}
		for i, ty := range p.resultTypes() {
			tests = append(tests, app("=", path.values[i].code, exampleValue(ty, row.values[len(p.params)+i])))
		}
		matching = append(matching, conjunction(tests...))
	}
	claims := []string{disjunction(matching...)}
	for _, safe := range p.safe {
		claims = append(claims, app("=>", safe.path, safe.test))
	}
	query := conjunction(p.domains, conjunction(assertions...), app("not", conjunction(claims...)))
	sat, values, err := p.solver.query(ctx, query, p.inputs.names, nil)
	if err != nil {
		return p.toolError(err)
	}
	if !sat {
		return nil
	}
	expected := row.values[len(p.params):]
	d := p.diagnostic("scenario", row.line, fmt.Sprintf("example cannot safely produce %v", expected))
	seed := uint64(0)
	d.Witness = &Witness{Kind: "example", Seed: &seed, Inputs: p.inputs.decode(values, p.params), Expect: expected}
	return &d
}

func exampleValue(ty, text string) string {
	if ty == "error" {
		if text == "nil" {
			return "false"
		}
		return "true"
	}
	return integerCode(text)
}
