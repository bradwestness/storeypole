package storeypole

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"
)

type refinementRequest struct {
	iface    specFile
	receiver string
}

type contractOverlay struct {
	iface          specFile
	implementation entry
	prototype      function
}

func (w *dependencyWorkspace) overlays(entries []entry) ([]contractOverlay, *Diagnostic) {
	seen := make(map[string]bool)
	var overlays []contractOverlay
	for _, e := range entries {
		if seen[e.spec] {
			continue
		}
		seen[e.spec] = true
		for _, request := range w.refinements[e.spec] {
			for _, prototype := range request.iface.spec.functions {
				overlay, d := request.overlay(e, entries, prototype)
				if d != nil {
					return nil, d
				}
				overlays = append(overlays, overlay)
			}
		}
	}
	return overlays, nil
}

func (r refinementRequest) overlay(root entry, entries []entry, prototype function) (contractOverlay, *Diagnostic) {
	name := prototype.name
	if r.receiver != "" {
		name = r.receiver + "::" + name
	}
	index := slices.IndexFunc(entries, func(e entry) bool { return e.spec == root.spec && e.name == name })
	if index < 0 {
		return contractOverlay{}, missingRefinement(root, r.iface, name)
	}
	implementation := entries[index]
	if r.receiver != "" {
		if implementation.receiver != r.receiver || len(implementation.params) == 0 {
			return contractOverlay{}, missingRefinement(root, r.iface, name)
		}
		prototype.params = append([]parameter{implementation.params[0]}, prototype.params...)
		prototype.name = name
	}
	if !sameSignature(implementation.function, prototype) {
		return contractOverlay{}, missingRefinement(root, r.iface, name)
	}
	return contractOverlay{iface: r.iface, implementation: implementation, prototype: prototype}, nil
}

func missingRefinement(root entry, iface specFile, name string) *Diagnostic {
	d := root.diagnostic("export", root.line, fmt.Sprintf("interface %s requires matching signature %s", iface.spec.name, name))
	return &d
}

func sameSignature(a, b function) bool {
	if len(a.params) != len(b.params) || !slices.Equal(a.resultTypes(), b.resultTypes()) {
		return false
	}
	for i, parameter := range a.params {
		if parameter.goType != b.params[i].goType {
			return false
		}
	}
	return true
}

func (o contractOverlay) verify(ctx context.Context, active map[*ssa.Function]entry, links goLinks, z3 string, report *Report) *Diagnostic {
	prototype := o.implementation
	prototype.function = o.prototype
	prototype.enums = o.implementation.enums
	prototype.records = o.implementation.records
	prototype.spec = o.iface.path
	p, err := newProof(prototype, lowering{entries: active, links: links, stack: make(map[*ssa.Function]bool)}, z3)
	if err != nil {
		d := prototype.diagnostic("proof", prototype.line, fmt.Sprintf("refinement of %s: %v", o.iface.spec.name, err))
		return &d
	}
	if err := o.interfaceInvariants(p); err != nil {
		d := prototype.diagnostic("proof", prototype.line, err.Error())
		return &d
	}
	givens, err := preconditionsWithAux(o.implementation, p.inputs.args, p.aux)
	if err != nil {
		d := prototype.diagnostic("proof", prototype.line, err.Error())
		return &d
	}
	p.solver.decls = slices.Clone(p.aux.decls)
	p.domains = conjunction(p.domains, conjunction(p.aux.axioms...))
	for _, given := range givens {
		p.safe = append(p.safe, obligation{path: "true", test: conjunction(given.safe, given.claim),
			note: "interface preconditions must establish every implementation precondition"})
	}
	d := p.verify(ctx)
	report.Summary.Proofs += p.proofs
	if d != nil {
		d.Message = "refinement of " + o.iface.spec.name + ": " + strings.TrimSpace(d.Message)
	}
	return d
}

func (o contractOverlay) interfaceInvariants(p *proof) error {
	byType := make(map[string][]recordInvariant)
	for _, invariant := range o.iface.spec.invariants {
		record := o.implementation.records[invariant.name]
		if record == nil {
			return fmt.Errorf("interface %s requires a declared record %s", o.iface.spec.name, invariant.name)
		}
		invariant.constants = o.iface.spec.constants
		invariant.overflow = o.iface.overflow
		invariant.enums = o.implementation.enums
		byType[invariant.name] = append(byType[invariant.name], invariant)
	}
	p.recordGivens = nil
	for i, input := range p.inputs.args {
		implementation, err := recordConditions(input)
		if err != nil {
			return err
		}
		if i == 0 && o.implementation.receiver != "" {
			p.recordGivens = append(p.recordGivens, implementation...)
		} else {
			for _, claim := range implementation {
				p.safe = append([]obligation{{path: "true", test: claim, note: "interface input must establish implementation invariants"}}, p.safe...)
			}
		}

		claims, err := overlayClaims(input, byType)
		if err != nil {
			return err
		}
		p.recordGivens = append(p.recordGivens, claims...)
	}
	for _, out := range p.returns {
		if err := addOverlayOutputs(p, out, byType); err != nil {
			return err
		}
	}
	return nil
}

func overlayClaims(input term, byType map[string][]recordInvariant) ([]string, error) {
	if input.record == nil {
		return nil, nil
	}
	var result []string
	for _, invariant := range byType[input.record.name] {
		claim, err := invariant.compile(input)
		if err != nil {
			return nil, err
		}
		result = append(result, claim)
	}
	return result, nil
}

func addOverlayOutputs(p *proof, out returned, byType map[string][]recordInvariant) error {
	path := recordReturnPath(out)
	for _, value := range out.values {
		claims, err := overlayClaims(value, byType)
		if err != nil {
			return err
		}
		for _, claim := range claims {
			p.safe = append(p.safe, obligation{path: path, test: claim, note: "result must satisfy the interface record invariant"})
		}
	}
	for _, param := range p.params {
		if param.mut {
			value := currentParameterValues(p.entry, out.memory)[param.name]
			claims, err := overlayClaims(value, byType)
			if err != nil {
				return err
			}
			for _, claim := range claims {
				p.safe = append(p.safe, obligation{path: out.path, test: claim, note: "mutated input must satisfy the interface record invariant"})
			}
		}
	}
	return nil
}
