package storeypole

import (
	"cmp"
	"io"
	"slices"
	"strconv"
)

// ASTReport describes parsing in VerifiedMark v0.2 format.
type ASTReport struct {
	SchemaVersion string       `json:"schema_version"`
	Profile       string       `json:"profile"`
	Passed        bool         `json:"passed"`
	Spec          *DocumentAST `json:"spec,omitempty"`
	Diagnostics   []Diagnostic `json:"diagnostics"`
}

// DocumentAST is a parsed portable Core or draft Go profile document.
type DocumentAST struct {
	Name          string            `json:"name"`
	Description   string            `json:"description,omitempty"`
	Kind          string            `json:"document_kind"`
	Permissions   PermissionAST     `json:"permissions"`
	Limits        LimitsAST         `json:"limits"`
	Constants     []ConstantAST     `json:"constants"`
	Invariants    []any             `json:"invariants"`
	Implements    []any             `json:"implements"`
	Imports       []any             `json:"imports"`
	Bindings      []any             `json:"bindings"`
	Functions     []FunctionAST     `json:"functions"`
	StateMachines []any             `json:"state_machines"`
	Sequences     []any             `json:"sequences"`
	Topology      string            `json:"topology,omitempty"`
	ExpectFailure map[string]string `json:"expect_failure,omitempty"`
}

// PermissionAST records the capability policy as written in the spec.
type PermissionAST struct {
	Mode         string   `json:"mode"`
	Capabilities []string `json:"capabilities"`
	Denied       []string `json:"denied,omitempty"`
}

func emptyPermissions() PermissionAST {
	return PermissionAST{Mode: "unspecified", Capabilities: []string{}}
}

// LimitsAST records the active arithmetic mode and other limit directives.
type LimitsAST struct {
	Overflow   string            `json:"overflow"`
	Directives map[string]string `json:"directives"`
}

// ConstantAST preserves the declared constant and source line.
type ConstantAST struct {
	Name string `json:"name"`
	Raw  string `json:"raw_value"`
	Line int    `json:"line"`
}

// FunctionAST is a behavior declaration, its contracts, and its examples.
type FunctionAST struct {
	Description     string            `json:"-"`
	ParameterDocs   map[string]string `json:"-"`
	Name            string            `json:"name"`
	Parameters      []ParameterAST    `json:"parameters"`
	Return          string            `json:"return_type"`
	Line            int               `json:"line"`
	UncheckedReason string            `json:"unchecked_reason,omitempty"`
	Contracts       []ContractAST     `json:"contracts"`
	Examples        *ExampleAST       `json:"examples,omitempty"`
	Cases           []CaseAST         `json:"cases"`
	Scenarios       []any             `json:"scenarios"`
	Fuzz            []any             `json:"fuzz"`
	Simulate        []any             `json:"simulate"`
}

// ParameterAST keeps a parameter's spec name and type spelling.
type ParameterAST struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// ContractAST preserves a precondition, postcondition, or guarded postcondition.
type ContractAST struct {
	Kind      string `json:"kind"`
	Condition string `json:"condition,omitempty"`
	Expr      string `json:"expression"`
	Line      int    `json:"line"`
}

// ExampleAST preserves the table headers and original cell values.
type ExampleAST struct {
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
}

// CaseAST preserves the label and original values of a named example.
type CaseAST struct {
	Label    string            `json:"label"`
	Bindings map[string]string `json:"bindings"`
}

// Parse checks the supported Core and Go draft syntax and returns its AST.
func Parse(r io.Reader) ASTReport {
	spec, err := parse(r)
	return goAST(spec, spec.kind, err)
}

// ParseGoFile parses a paired Go specification and resolves spec-local fixtures.
func ParseGoFile(path string) ASTReport {
	spec, err := readGoSpec(path)
	return goAST(spec, spec.kind, err)
}

// ParseManifest parses a directory manifest for the draft Go profile.
func ParseManifest(r io.Reader) ASTReport {
	spec, err := parseManifest(r)
	return goAST(spec, "manifest", err)
}

func goAST(spec specification, kind string, err error) ASTReport {
	report := ASTReport{SchemaVersion: astSchemaVersion, Profile: goProfileID, Diagnostics: []Diagnostic{}}
	if err != nil {
		diagnostic := parseDiagnostic(err)
		diagnostic.Severity = "error"
		report.Diagnostics = append(report.Diagnostics, diagnostic)
		return report
	}
	report.Passed = true
	report.Spec = renderDocument(spec)
	report.Spec.Kind = kind
	return report
}

func renderDocument(spec specification) *DocumentAST {
	model := &DocumentAST{
		Name: spec.name, Description: spec.description, Kind: "behavior", Permissions: emptyPermissions(),
		Limits:    LimitsAST{Overflow: string(spec.policy.arithmetic()), Directives: map[string]string{}},
		Constants: []ConstantAST{}, Invariants: []any{}, Implements: []any{}, Imports: []any{}, Bindings: []any{},
		Functions: []FunctionAST{}, StateMachines: []any{}, Sequences: []any{},
	}
	if spec.policy.instructions > 0 {
		model.Limits.Directives["instructions"] = strconv.Itoa(spec.policy.instructions)
	}
	if spec.policy.permissions.Mode != "" {
		model.Permissions = spec.policy.permissions
	}
	for name, item := range spec.constants {
		model.Constants = append(model.Constants, ConstantAST{Name: name, Raw: item.raw, Line: item.line})
	}
	slices.SortFunc(model.Constants, func(a, b ConstantAST) int { return cmp.Compare(a.Line, b.Line) })
	for _, fn := range spec.functions {
		model.Functions = append(model.Functions, renderFunction(fn))
		for _, suite := range fn.workloads.machines {
			model.StateMachines = append(model.StateMachines, suite.ast)
		}
		for _, suite := range fn.workloads.sequences {
			model.Sequences = append(model.Sequences, suite.ast)
		}
	}
	for _, suite := range spec.machines {
		model.StateMachines = append(model.StateMachines, suite.ast)
	}
	for _, suite := range spec.sequences {
		model.Sequences = append(model.Sequences, suite.ast)
	}
	if e := spec.expectFailure; e != nil {
		model.ExpectFailure = map[string]string{"stage": e.stage}
		if e.contains != "" {
			model.ExpectFailure["contains"] = e.contains
		}
	}
	for _, invariant := range spec.invariants {
		model.Invariants = append(model.Invariants, map[string]any{"type_name": invariant.name, "expression": invariant.expr, "line": invariant.line})
	}
	spec.dependencies.render(model)
	return model
}

func renderFunction(fn function) FunctionAST {
	model := FunctionAST{
		Name: fn.name, Description: fn.description, ParameterDocs: fn.parameterDocs, Line: fn.line, Return: fn.surface, UncheckedReason: fn.uncheckedReason, Parameters: []ParameterAST{},
		Contracts: []ContractAST{}, Cases: []CaseAST{}, Scenarios: []any{}, Fuzz: []any{}, Simulate: []any{},
	}
	for _, p := range fn.params {
		model.Parameters = append(model.Parameters, ParameterAST{Name: p.name, Type: p.surface})
	}
	for _, clause := range fn.contracts {
		kind := "returns"
		if clause.given {
			kind = "given"
		} else if clause.guard != "" {
			kind = "when_returns"
		}
		model.Contracts = append(model.Contracts, ContractAST{Kind: kind, Condition: clause.guard, Expr: clause.expr, Line: clause.line})
	}
	for _, suite := range fn.workloads.scenarios {
		model.Scenarios = append(model.Scenarios, suite.AST())
	}
	for _, suite := range fn.workloads.fuzz {
		model.Fuzz = append(model.Fuzz, suite.AST())
	}
	for _, suite := range fn.workloads.simulations {
		model.Simulate = append(model.Simulate, suite.AST())
	}
	headers, _ := tableColumns(fn)
	for _, row := range fn.rows {
		if row.label != "" {
			model.Cases = append(model.Cases, CaseAST{Label: row.label, Bindings: caseBindings(headers, row)})
			continue
		}
		if model.Examples == nil {
			model.Examples = &ExampleAST{Headers: row.headers}
		}
		model.Examples.Rows = append(model.Examples.Rows, row.source)
	}
	return model
}

func caseBindings(headers []string, row example) map[string]string {
	bindings := make(map[string]string, len(headers)+2)
	for i, header := range headers {
		bindings[header] = row.raw[i]
	}
	if row.seed != nil {
		bindings["seed"] = strconv.FormatUint(*row.seed, 10)
	}
	if row.stdout != nil {
		bindings["stdout"] = strconv.Quote(*row.stdout)
	}
	return bindings
}
