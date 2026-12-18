package storeypole

import (
	"cmp"
	"io"
	"slices"
)

// ASTReport describes parsing under the draft Go profile in VerifiedMark v0.2 format.
type ASTReport struct {
	SchemaVersion string       `json:"schema_version"`
	Profile       string       `json:"profile"`
	Passed        bool         `json:"passed"`
	Spec          *DocumentAST `json:"spec,omitempty"`
	Diagnostics   []Diagnostic `json:"diagnostics"`
}

// DocumentAST is the parsed Go profile document.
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
	Name       string         `json:"name"`
	Parameters []ParameterAST `json:"parameters"`
	Return     string         `json:"return_type"`
	Line       int            `json:"line"`
	Contracts  []ContractAST  `json:"contracts"`
	Examples   *ExampleAST    `json:"examples,omitempty"`
	Cases      []CaseAST      `json:"cases"`
	Scenarios  []any          `json:"scenarios"`
	Fuzz       []any          `json:"fuzz"`
	Simulate   []any          `json:"simulate"`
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
	report := ASTReport{SchemaVersion: "verifiedmark-ast/0.2", Profile: "verifiedmark-go/0.2", Diagnostics: []Diagnostic{}}
	spec, err := parse(r)
	if err != nil {
		diagnostic := parseDiagnostic(err)
		diagnostic.Severity = "error"
		report.Diagnostics = append(report.Diagnostics, diagnostic)
		return report
	}
	report.Passed = true
	report.Spec = renderDocument(spec)
	return report
}

func renderDocument(spec specification) *DocumentAST {
	model := &DocumentAST{
		Name: spec.name, Kind: "behavior", Permissions: PermissionAST{Mode: "unspecified", Capabilities: []string{}},
		Limits:    LimitsAST{Overflow: "checked", Directives: map[string]string{}},
		Constants: []ConstantAST{}, Invariants: []any{}, Implements: []any{}, Imports: []any{}, Bindings: []any{},
		Functions: []FunctionAST{}, StateMachines: []any{}, Sequences: []any{},
	}
	if spec.capability != "" {
		model.Permissions = PermissionAST{Mode: "only", Capabilities: []string{spec.capability}}
	}
	for name, item := range spec.constants {
		model.Constants = append(model.Constants, ConstantAST{Name: name, Raw: item.raw, Line: item.line})
	}
	slices.SortFunc(model.Constants, func(a, b ConstantAST) int { return cmp.Compare(a.Line, b.Line) })
	for _, fn := range spec.functions {
		model.Functions = append(model.Functions, renderFunction(fn))
	}
	return model
}

func renderFunction(fn function) FunctionAST {
	model := FunctionAST{
		Name: fn.name, Line: fn.line, Return: fn.surface, Parameters: []ParameterAST{},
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
	headers, _ := tableColumns(fn)
	for _, row := range fn.rows {
		if row.label != "" {
			bindings := make(map[string]string, len(headers))
			for i, header := range headers {
				bindings[header] = row.raw[i]
			}
			model.Cases = append(model.Cases, CaseAST{Label: row.label, Bindings: bindings})
			continue
		}
		if model.Examples == nil {
			model.Examples = &ExampleAST{Headers: headers}
		}
		model.Examples.Rows = append(model.Examples.Rows, row.raw)
	}
	return model
}
