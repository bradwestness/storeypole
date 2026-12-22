package storeypole

import (
	"context"
	"fmt"
	"go/token"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

type failureExpectation struct {
	stage    string
	contains string
	line     int
}

func (e *failureExpectation) matches(d *Diagnostic) bool {
	if e == nil || d == nil || isInconclusiveDiagnostic(d) {
		return false
	}
	return d.Stage == e.stage &&
		(strings.Contains(d.Message, e.contains) || strings.Contains(d.Target, e.contains))
}

func isInconclusiveDiagnostic(d *Diagnostic) bool {
	if d == nil || d.Stage == "tool" {
		return true
	}
	return strings.Contains(d.Message, "Z3 could not decide") ||
		strings.Contains(d.Message, "symbolic execution budget exceeded") ||
		strings.Contains(d.Message, "concrete instruction budget exceeded")
}

func (d *document) expectFailure(spec *specification) error {
	if spec.expectFailure != nil {
		return d.errorf("duplicate ## Expect Failure section")
	}
	body, err := d.subsection()
	if err != nil {
		return err
	}
	var model syntax.DocumentAST
	if err := syntax.ReadDirectives(&model, body, "expect failure"); err != nil {
		return err
	}
	spec.expectFailure = &failureExpectation{stage: model.ExpectFailure["stage"], contains: model.ExpectFailure["contains"], line: body.Heading.Number}
	return nil
}

func loadNativePackage(ctx context.Context, artifact string, fset *token.FileSet) (*packages.Package, *ssa.Package, error) {
	result, err := packages.Load(&packages.Config{
		Mode: packages.LoadSyntax | packages.NeedModule, Tests: true, Fset: fset,
		Dir: filepath.Dir(artifact), Context: ctx, Overlay: isolatePairedTests(artifact),
	}, ".")
	if err != nil {
		return nil, nil, err
	}
	for _, pkg := range result {
		if slices.Contains(pkg.GoFiles, artifact) || slices.Contains(pkg.CompiledGoFiles, artifact) {
			return createSSA(pkg)
		}
	}
	return nil, nil, fmt.Errorf("missing paired Go test implementation %s in the active build", display(artifact))
}

func isolatePairedTests(artifact string) map[string][]byte {
	paths, _ := filepath.Glob(filepath.Join(filepath.Dir(artifact), "*_test.go.v.md"))
	overlay := make(map[string][]byte)
	for _, path := range paths {
		other := strings.TrimSuffix(path, ".v.md")
		if other != artifact {
			overlay[other] = []byte("//go:build ignore\n\npackage ignored\n")
		}
	}
	return overlay
}

func createSSA(pkg *packages.Package) (*packages.Package, *ssa.Package, error) {
	if len(pkg.Errors) != 0 {
		return nil, nil, pkg.Errors[0]
	}
	if pkg.Types == nil || pkg.IllTyped {
		return nil, nil, fmt.Errorf("unable to type-check package %s", pkg.PkgPath)
	}
	prog, items := ssautil.Packages([]*packages.Package{pkg}, 0)
	if items[0] == nil {
		return nil, nil, fmt.Errorf("unable to build SSA for package %s", pkg.PkgPath)
	}
	prog.Build()
	return pkg, items[0], nil
}

func (w *dependencyWorkspace) excludedNegativeFiles() map[string]bool {
	excluded := make(map[string]bool)
	for _, path := range w.selected {
		file := w.files[path]
		if file.spec.kind == "behavior" && file.spec.expectFailure != nil {
			excluded[filepath.Clean(strings.TrimSuffix(path, ".v.md"))] = true
		}
	}
	return excluded
}

func (w *dependencyWorkspace) verifyNegativeBehaviors(ctx context.Context, options VerifyOptions, parent []*goVerification, links goLinks, report *Report) {
	paths := slices.Clone(w.selected)
	slices.Sort(paths)
	for _, path := range paths {
		file := w.files[path]
		if file.spec.kind != "behavior" || file.spec.expectFailure == nil || w.satisfiedNegative[path] {
			continue
		}
		partial := newReport()
		d := w.verifyNegativeBehavior(ctx, options, parent, links, file, &partial)
		if !recordNegativeOutcome(path, file.spec.expectFailure, d, &partial, report) {
			return
		}
	}
}

func (w *dependencyWorkspace) verifyNegativeBehavior(ctx context.Context, options VerifyOptions, parent []*goVerification, links goLinks, file specFile, report *Report) *Diagnostic {
	pkg, ir, err := loadPackage(ctx, filepath.Dir(file.path), w.fset)
	if err != nil {
		return suiteDiagnostic(file, "check", err.Error())
	}
	enums := packageEnums(pkg.Types)
	records := packageRecords(pkg.Types, enums)
	if d := checkInvariants(records, enums, []specFile{file}); d != nil {
		return d
	}
	entries, active := packageEntries(ir, []specFile{file}, enums, records)
	if d := linkSuiteSources(pkg, ir, active, enums, records, parent); d != nil {
		return d
	}
	run := goVerification{pkg: pkg, ir: ir, files: []specFile{file}, entries: entries, active: active}
	w.recordCheckedFiles(file.path, pkg.GoFiles)
	links, d := w.withWasmLinks(links, &run)
	if d != nil {
		return d
	}
	if d := checkCapabilities(pkg, ir, []specFile{file}, active, links); d != nil {
		return d
	}
	if d := checkPairedExports(pkg, entries, file.path); d != nil {
		return d
	}
	overlays, d := w.overlays(entries)
	if d != nil {
		return d
	}
	solver, err := resolveZ3(options)
	if err != nil {
		return suiteDiagnostic(file, "tool", err.Error())
	}
	run.overlays = overlays
	if d := run.prove(ctx, active, links, solver, report); d != nil {
		return d
	}
	if d := checkProofBudgets([]*goVerification{&run}); d != nil {
		return d
	}
	bySpec := entriesBySpec(append(slices.Clone(parent), &run))
	if d := run.scenarios(ctx, active, links, bySpec, w.sequenceTargets, report); d != nil {
		return d
	}
	verify := executableVerifier{ctx: ctx, entries: executableEntries(entries), bySpec: bySpec, sequenceTargets: w.sequenceTargets, active: active, links: links}
	if d := verify.runSimulations(entries, report); d != nil {
		return d
	}
	return w.verifyVacuity(ctx, []*goVerification{&run}, active, links, solver, report)
}

func (w *dependencyWorkspace) verifyTests(ctx context.Context, options VerifyOptions, parent []*goVerification, links goLinks, report *Report) {
	for _, path := range w.selected {
		file := w.files[path]
		if file.spec.kind != "tests" || w.satisfiedNegative[path] {
			continue
		}
		partial := newReport()
		d := w.verifySuite(ctx, options, parent, links, file, &partial)
		if !recordNegativeOutcome(path, file.spec.expectFailure, d, &partial, report) {
			return
		}
	}
}

func recordNegativeOutcome(path string, expectation *failureExpectation, d *Diagnostic, partial, report *Report) bool {
	if d != nil && !expectation.matches(d) {
		report.fail(*d)
		return false
	}
	if d == nil && expectation != nil {
		report.fail(Diagnostic{Stage: expectation.stage, Spec: display(path), Line: expectation.line,
			Message: fmt.Sprintf("expected failure at %s, but verification passed", expectation.stage)})
		return false
	}
	report.Summary.Specs++
	report.Summary.Proofs += partial.Summary.Proofs
	report.Summary.Examples += partial.Summary.Examples
	report.Summary.FuzzRuns += partial.Summary.FuzzRuns
	report.Summary.StateMachines += partial.Summary.StateMachines
	report.Summary.Simulations += partial.Summary.Simulations
	report.Summary.UncheckedExports += partial.Summary.UncheckedExports
	if partial.Summary.StubChecks != nil {
		if report.Summary.StubChecks == nil {
			report.Summary.StubChecks = &CompletenessMetric{}
		}
		report.Summary.StubChecks.Count += partial.Summary.StubChecks.Count
		report.Summary.StubChecks.Total += partial.Summary.StubChecks.Total
	}
	return true
}

func (w *dependencyWorkspace) verifySuite(ctx context.Context, options VerifyOptions, parent []*goVerification, links goLinks, file specFile, report *Report) *Diagnostic {
	artifact := strings.TrimSuffix(file.path, ".v.md")
	if !strings.HasSuffix(artifact, "_test.go") {
		return suiteDiagnostic(file, "check", "native Tests must pair with a Go _test.go implementation")
	}
	pkg, ir, err := loadNativePackage(ctx, artifact, w.fset)
	if err != nil {
		return suiteDiagnostic(file, "check", err.Error())
	}
	enums := packageEnums(pkg.Types)
	records := packageRecords(pkg.Types, enums)
	if d := checkInvariants(records, enums, []specFile{file}); d != nil {
		return d
	}
	entries, active := packageEntries(ir, []specFile{file}, enums, records)
	if d := linkSuiteSources(pkg, ir, active, enums, records, parent); d != nil {
		return d
	}
	run := goVerification{pkg: pkg, ir: ir, files: []specFile{file}, entries: entries, active: active}
	w.recordCheckedFiles(file.path, []string{artifact})
	links, d := w.withWasmLinks(links, &run)
	if d != nil {
		return d
	}
	if d := checkCapabilities(pkg, ir, []specFile{file}, active, links); d != nil {
		return d
	}
	if d := checkSuiteExports(pkg, entries); d != nil {
		return d
	}
	solver, err := resolveZ3(options)
	if err != nil {
		return suiteDiagnostic(file, "tool", err.Error())
	}
	if d := run.prove(ctx, active, links, solver, report); d != nil {
		return d
	}
	if d := checkProofBudgets([]*goVerification{&run}); d != nil {
		return d
	}
	bySpec := entriesBySpec(append(slices.Clone(parent), &run))
	if d := run.scenarios(ctx, active, links, bySpec, w.sequenceTargets, report); d != nil {
		return d
	}
	verify := executableVerifier{ctx: ctx, entries: executableEntries(entries), bySpec: bySpec, sequenceTargets: w.sequenceTargets, active: active, links: links}
	if d := verify.runSuiteFunctions(entries, report); d != nil {
		return d
	}
	return verify.runSimulations(entries, report)
}

func linkSuiteSources(pkg *packages.Package, ir *ssa.Package, active map[*ssa.Function]entry, enums map[string]*enumDefinition, records map[string]*recordDefinition, parent []*goVerification) *Diagnostic {
	for fn, e := range allActiveEntries(parent) {
		active[fn] = e
	}
	for _, production := range parent {
		if production.pkg.PkgPath == pkg.PkgPath {
			if d := checkInvariants(records, enums, production.files); d != nil {
				return d
			}
			_, copied := packageEntries(ir, production.files, enums, records)
			for fn, e := range copied {
				active[fn] = e
			}
		}
	}

	return nil
}

func checkSuiteExports(pkg *packages.Package, entries []entry) *Diagnostic {
	seen := make(map[string]bool)
	for _, e := range entries {
		if err := bindingError(e, pkg, seen); err != nil {
			d := e.diagnostic("export", e.line, err.Error())
			return &d
		}
		seen[e.name] = true
	}
	return nil
}

func (v executableVerifier) runSuiteFunctions(entries []entry, report *Report) *Diagnostic {
	for _, e := range entries {
		scope := v.scope(e, newVirtualHost(0), nil)
		call, err := scope.run.invoke(e, nil)
		if err != nil {
			return executableFailure(e, "scenario", "scenario", e.line, 0, nil, nil, nil, err.Error())
		}
		if e.result == "bool" && invocationValue(call).data != true {
			return executableFailure(e, "scenario", "scenario", e.line, 0, nil, true, invocationValue(call).report(), "native test returned false")
		}
		report.Summary.Examples++
	}
	return nil
}

func suiteDiagnostic(file specFile, stage, message string) *Diagnostic {
	return &Diagnostic{Stage: stage, Spec: display(file.path), Message: message}
}
