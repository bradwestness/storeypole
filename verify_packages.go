package storeypole

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

type goVerification struct {
	pkg      *packages.Package
	ir       *ssa.Package
	files    []specFile
	entries  []entry
	active   map[*ssa.Function]entry
	overlays []contractOverlay
	budgets  []proofBudget
}

func (w *dependencyWorkspace) packages(ctx context.Context, report *Report) []*goVerification {
	groups := make(map[string][]specFile)
	paths := slices.Clone(w.selected)
	slices.Sort(paths)
	for _, path := range paths {
		file := w.files[path]
		if file.spec.kind == "tests" || file.spec.expectFailure != nil || w.satisfiedNegative[path] {
			continue
		}
		if file.spec.kind == "interface" {
			if d := checkInterfaceArtifact(file); d != nil {
				report.fail(*d)
				return nil
			}
			report.Summary.Specs++
			continue
		}
		dir := filepath.Dir(path)
		groups[dir] = append(groups[dir], file)
	}
	dirs := make([]string, 0, len(groups))
	for dir := range groups {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	items := make([]*goVerification, 0, len(dirs))
	for _, dir := range dirs {
		pkg, ir, err := loadPackage(ctx, dir, w.fset)
		if err != nil {
			report.fail(Diagnostic{Stage: "check", Spec: display(groups[dir][0].path), Message: err.Error()})
			return nil
		}
		enums := packageEnums(pkg.Types)
		records := packageRecords(pkg.Types, enums)
		if d := checkInvariants(records, enums, groups[dir]); d != nil {
			report.fail(*d)
			return nil
		}
		entries, active := packageEntries(ir, groups[dir], enums, records)
		for _, file := range groups[dir] {
			w.recordCheckedFiles(file.path, pkg.GoFiles)
		}
		items = append(items, &goVerification{pkg: pkg, ir: ir, files: groups[dir], entries: entries, active: active})
	}
	return items
}

func (w *dependencyWorkspace) verify(ctx context.Context, options VerifyOptions, report *Report) {
	items := w.packages(ctx, report)
	if !report.Passed {
		return
	}
	links, d := w.goLinks(items)
	if d != nil {
		report.fail(*d)
		return
	}
	if len(items) == 0 {
		w.verifyNegativeAndTests(ctx, options, items, links, report)
		return
	}
	active := allActiveEntries(items)
	if d := w.verifyProduction(ctx, options, items, active, links, report); d != nil {
		report.fail(*d)
		return
	}
	w.verifyNegativeAndTests(ctx, options, items, links, report)
}

func (w *dependencyWorkspace) verifyProduction(ctx context.Context, options VerifyOptions, items []*goVerification, active map[*ssa.Function]entry, links goLinks, report *Report) *Diagnostic {
	for _, item := range items {
		if d := checkCapabilities(item.pkg, item.ir, item.files, active, links); d != nil {
			return d
		}
	}
	for _, item := range items {
		if d := item.export(w, report); d != nil {
			return d
		}
	}
	solver, err := resolveZ3(options)
	if err != nil {
		return &Diagnostic{Stage: "tool", Message: fmt.Sprintf("locate Z3: %v", err)}
	}
	for _, item := range items {
		if d := item.prove(ctx, active, links, solver, report); d != nil {
			return d
		}
	}
	if d := checkProofBudgets(items); d != nil {
		return d
	}
	if d := w.verifyExecutableItems(ctx, items, active, links, report); d != nil {
		return d
	}
	return w.verifyVacuity(ctx, items, active, links, solver, report)
}

func (w *dependencyWorkspace) verifyExecutableItems(ctx context.Context, items []*goVerification, active map[*ssa.Function]entry, links goLinks, report *Report) *Diagnostic {
	bySpec := entriesBySpec(items)
	for _, item := range items {
		if d := item.scenarios(ctx, active, links, bySpec, w.sequenceTargets, report); d != nil {
			return d
		}
	}
	for _, item := range items {
		verify := executableVerifier{ctx: ctx, entries: executableEntries(item.entries), bySpec: bySpec, sequenceTargets: w.sequenceTargets, active: active, links: links}
		if d := verify.runSimulations(item.entries, report); d != nil {
			return d
		}
	}
	return nil
}

func entriesBySpec(items []*goVerification) map[string]map[string]entry {
	result := make(map[string]map[string]entry)
	for _, item := range items {
		for _, e := range item.entries {
			if result[e.spec] == nil {
				result[e.spec] = make(map[string]entry)
			}
			result[e.spec][e.name] = e
		}
	}
	return result
}

func (w *dependencyWorkspace) verifyNegativeAndTests(ctx context.Context, options VerifyOptions, items []*goVerification, links goLinks, report *Report) {
	w.verifyNegativeBehaviors(ctx, options, items, links, report)
	if report.Passed {
		w.verifyTests(ctx, options, items, links, report)
	}
}

func allActiveEntries(items []*goVerification) map[*ssa.Function]entry {
	active := make(map[*ssa.Function]entry)
	for _, item := range items {
		for fn, e := range item.active {
			active[fn] = e
		}
	}
	return active
}

func resolveZ3(options VerifyOptions) (string, error) {
	z3 := options.Z3
	if z3 == "" {
		z3 = "z3"
	}
	return exec.LookPath(z3)
}

func (p *goVerification) export(w *dependencyWorkspace, report *Report) *Diagnostic {
	if d := checkExports(p.pkg, p.entries, w.excludedNegativeFiles()); d != nil {
		return d
	}
	overlays, d := w.overlays(p.entries)
	if d == nil {
		p.overlays = overlays
		report.Summary.Specs += len(p.files)
	}
	return d
}

func (p *goVerification) prove(ctx context.Context, active map[*ssa.Function]entry, links goLinks, solver string, report *Report) *Diagnostic {
	for _, e := range p.entries {
		l := lowering{entries: active, links: links, stack: make(map[*ssa.Function]bool)}
		model, err := newProof(e, l, solver)
		if err != nil {
			d := e.diagnostic("proof", e.line, err.Error())
			return &d
		}
		diagnostic := model.verify(ctx)
		report.Summary.Proofs += model.proofs
		if diagnostic != nil {
			return diagnostic
		}
		p.budgets = append(p.budgets, proofBudget{entry: e, instructions: model.instructions})
	}
	for _, overlay := range p.overlays {
		if d := overlay.verify(ctx, active, links, solver, report); d != nil {
			return d
		}
	}
	return nil
}

func (p *goVerification) scenarios(ctx context.Context, active map[*ssa.Function]entry, links goLinks, bySpec map[string]map[string]entry, targets map[sequenceKey]map[string]string, report *Report) *Diagnostic {
	verify := executableVerifier{ctx: ctx, entries: executableEntries(p.entries), bySpec: bySpec, sequenceTargets: targets, active: active, links: links}
	for _, e := range p.entries {
		for _, row := range e.rows {
			if d := verify.example(e, row); d != nil {
				return d
			}
			report.Summary.Examples++
		}
	}
	return verify.runScenarios(p.entries, report)
}

func checkProofBudgets(items []*goVerification) *Diagnostic {
	for _, item := range items {
		for _, budget := range item.budgets {
			if d := budget.check(); d != nil {
				return d
			}
		}
	}
	return nil
}
