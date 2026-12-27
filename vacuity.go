package storeypole

import (
	"context"
	"fmt"
	"slices"

	"golang.org/x/tools/go/ssa"
)

type trivialStub struct {
	smt         term
	concrete    concreteValue
	reportValue any
}

func trivialStubsFor(e entry) []trivialStub {
	if e.withError || e.enums[e.result] != nil || e.records[e.result] != nil {
		return nil
	}
	switch e.result {
	case "bool":
		return []trivialStub{
			{smt: term{code: "true", sort: boolean}, concrete: concreteBool(true), reportValue: true},
			{smt: term{code: "false", sort: boolean}, concrete: concreteBool(false), reportValue: false},
		}
	case "int32":
		return []trivialStub{
			{smt: term{code: "0", sort: integer, bits: 32}, concrete: concreteInt(0, 32), reportValue: int64(0)},
		}
	case "int64":
		return []trivialStub{
			{smt: term{code: "0", sort: integer, bits: 64}, concrete: concreteInt(0, 64), reportValue: int64(0)},
		}
	case "string":
		return []trivialStub{
			{smt: term{code: smtBytes(""), sort: textSort}, concrete: concreteValue{data: ""}, reportValue: ""},
		}
	case "[]byte":
		return []trivialStub{
			{smt: term{code: smtBytes(""), sort: bytesSort}, concrete: concreteValue{data: []byte{}}, reportValue: ""},
		}
	default:
		return nil
	}
}

func (w *dependencyWorkspace) verifyVacuity(
	ctx context.Context,
	items []*goVerification,
	active map[*ssa.Function]entry,
	links goLinks,
	z3 string,
	report *Report,
) *Diagnostic {
	bySpec := entriesBySpec(items)
	checkedTotal, checkedPassed := 0, 0
	for _, item := range items {
		for _, e := range item.entries {
			if e.uncheckedReason != "" {
				report.Summary.UncheckedExports++
				continue
			}
			stubs := trivialStubsFor(e)
			if len(stubs) == 0 {
				continue
			}
			checkedTotal++
			if d := checkExportVacuity(ctx, item, e, stubs, active, links, bySpec, w.sequenceTargets, z3); d != nil {
				return d
			}
			checkedPassed++
		}
	}
	if checkedTotal > 0 {
		if report.Summary.StubChecks == nil {
			report.Summary.StubChecks = &CompletenessMetric{}
		}
		report.Summary.StubChecks.Count += checkedPassed
		report.Summary.StubChecks.Total += checkedTotal
	}
	return nil
}

func checkExportVacuity(
	ctx context.Context,
	item *goVerification,
	e entry,
	stubs []trivialStub,
	active map[*ssa.Function]entry,
	links goLinks,
	bySpec map[string]map[string]entry,
	sequenceTargets map[sequenceKey]map[string]string,
	z3 string,
) *Diagnostic {
	for _, stub := range stubs {
		refuted, err := isStubRefuted(ctx, item, e, stub, active, links, bySpec, sequenceTargets, z3)
		if err != nil {
			d := e.diagnostic("tool", e.line, err.Error())
			return &d
		}
		if !refuted {
			d := e.diagnostic("vacuity", e.line, fmt.Sprintf("trivial constant stub %v satisfies all declared contracts and checks for %s", stub.reportValue, e.name))
			d.Witness = &Witness{Kind: "vacuity", Actual: stub.reportValue}
			return &d
		}
	}
	return nil
}

func isStubRefuted(
	ctx context.Context,
	item *goVerification,
	e entry,
	stub trivialStub,
	active map[*ssa.Function]entry,
	links goLinks,
	bySpec map[string]map[string]entry,
	sequenceTargets map[sequenceKey]map[string]string,
	z3 string,
) (bool, error) {
	if stubRefutedByExamples(e, stub) {
		return true, nil
	}
	refuted, err := stubRefutedByContracts(ctx, e, item.overlays, stub, z3)
	if err != nil || refuted {
		return refuted, err
	}
	return stubRefutedByWorkloads(ctx, item, e, stub, active, links, bySpec, sequenceTargets), nil
}

func stubRefutedByExamples(e entry, stub trivialStub) bool {
	for _, row := range e.rows {
		if (row.stdout != nil && *row.stdout != "") || (row.stderr != nil && *row.stderr != "") {
			return true
		}
		_, expected, err := concreteExample(e, row)
		if err != nil || len(expected) == 0 {
			continue
		}
		if !concreteEqual(stub.concrete, expected[0]) {
			return true
		}
	}
	return false
}

func stubRefutedByContracts(ctx context.Context, e entry, overlays []contractOverlay, stub trivialStub, z3 string) (bool, error) {
	clauses := collectExportPostconditions(e, overlays)
	if len(clauses) == 0 {
		return false, nil
	}
	inputs := inputsFor(e.function)
	var recordGivens []string
	for _, arg := range inputs.args {
		claims, err := recordConditions(arg)
		if err != nil {
			return false, err
		}
		recordGivens = append(recordGivens, claims...)
	}
	baseAux := &smtAux{}
	givens, err := preconditionsWithAux(e, inputs.args, baseAux)
	if err != nil {
		return false, err
	}
	givenClaims := make([]string, 0, len(givens))
	for _, g := range givens {
		givenClaims = append(givenClaims, g.claim)
	}
	assumptions := conjunction(
		conjunction(inputs.domains...),
		conjunction(recordGivens...),
		conjunction(givenClaims...),
		conjunction(baseAux.axioms...),
	)
	baseSolver := solver{
		path:    z3,
		program: smtProgram(flattenInputs(inputs.args), nil),
		decls:   slices.Clone(baseAux.decls),
	}
	scope := contractScope{names: contractNames(e.function, inputs.args), overflow: e.overflow}
	for _, clause := range clauses {
		clauseAux := &smtAux{countID: baseAux.countID, hasPermDecl: baseAux.hasPermDecl}
		scope.aux = clauseAux
		claim, err := compileContract(clause, scope, []term{stub.smt})
		if err != nil {
			return false, err
		}
		query := conjunction(assumptions, conjunction(clauseAux.axioms...), app("not", claim))
		sat, _, err := baseSolver.withDecls(clauseAux.decls).query(ctx, query, nil, nil)
		if err != nil {
			return false, err
		}
		if sat {
			return true, nil
		}
	}
	return false, nil
}

func collectExportPostconditions(e entry, overlays []contractOverlay) []contract {
	var clauses []contract
	for _, clause := range e.contracts {
		if !clause.given {
			clauses = append(clauses, clause)
		}
	}
	for _, overlay := range overlays {
		if overlay.implementation.spec != e.spec || overlay.implementation.name != e.name {
			continue
		}
		for _, clause := range overlay.prototype.contracts {
			if !clause.given {
				clauses = append(clauses, clause)
			}
		}
	}
	return clauses
}

func stubRefutedByWorkloads(
	ctx context.Context,
	item *goVerification,
	e entry,
	stub trivialStub,
	active map[*ssa.Function]entry,
	links goLinks,
	bySpec map[string]map[string]entry,
	sequenceTargets map[sequenceKey]map[string]string,
) bool {
	var specEntries []entry
	hasWorkloads := false
	for _, candidate := range item.entries {
		if candidate.spec != e.spec {
			continue
		}
		specEntries = append(specEntries, candidate)
		if !candidate.workloads.empty() {
			hasWorkloads = true
		}
	}
	if !hasWorkloads {
		return false
	}
	val := stub.concrete
	verifier := executableVerifier{
		ctx:             ctx,
		entries:         executableEntries(item.entries),
		bySpec:          bySpec,
		sequenceTargets: sequenceTargets,
		active:          active,
		links:           links,
		stubFn:          e.impl,
		stubVal:         &val,
	}
	scratch := newReport()
	if d := verifier.runScenarios(specEntries, &scratch); d != nil {
		return true
	}
	if d := verifier.runSimulations(specEntries, &scratch); d != nil {
		return true
	}
	return false
}
