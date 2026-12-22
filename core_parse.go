package storeypole

import (
	"io"

	"github.com/bradwestness/storeypole/internal/syntax"
)

// ParseCore parses the portable Core document structure independently of Go binding.
func ParseCore(r io.Reader) ASTReport {
	report := ASTReport{SchemaVersion: astSchemaVersion, Profile: coreVersionID, Diagnostics: []Diagnostic{}}
	model, err := syntax.Parse(r)
	if err != nil {
		d := parseDiagnostic(err)
		d.Severity = "error"
		report.Diagnostics = append(report.Diagnostics, d)
		return report
	}
	report.Passed, report.Spec = true, fromCoreAST(model)
	return report
}

func fromCoreAST(parsed *syntax.DocumentAST) *DocumentAST {
	// Keep Storeypole's public named types independent of parser internals.
	doc := &DocumentAST{
		Name: parsed.Name, Description: parsed.Description, Kind: parsed.Kind,
		Permissions: PermissionAST(parsed.Permissions), Limits: LimitsAST(parsed.Limits),
		Constants: make([]ConstantAST, 0, len(parsed.Constants)), Invariants: parsed.Invariants,
		Implements: parsed.Implements, Imports: parsed.Imports, Bindings: parsed.Bindings,
		Functions: make([]FunctionAST, 0, len(parsed.Functions)), StateMachines: parsed.StateMachines,
		Sequences: parsed.Sequences, Topology: parsed.Topology, ExpectFailure: parsed.ExpectFailure,
	}
	for _, constant := range parsed.Constants {
		doc.Constants = append(doc.Constants, ConstantAST(constant))
	}
	for _, function := range parsed.Functions {
		doc.Functions = append(doc.Functions, fromCoreFunction(function))
	}
	return doc
}

func fromCoreFunction(parsed syntax.FunctionAST) FunctionAST {
	fn := FunctionAST{
		Name: parsed.Name, Description: parsed.Description, ParameterDocs: parsed.ParameterDocs,
		Return: parsed.Return, Line: parsed.Line, UncheckedReason: parsed.UncheckedReason,
		Parameters: make([]ParameterAST, 0, len(parsed.Parameters)),
		Contracts:  make([]ContractAST, 0, len(parsed.Contracts)),
		Examples:   (*ExampleAST)(parsed.Examples), Cases: make([]CaseAST, 0, len(parsed.Cases)),
		Scenarios: parsed.Scenarios, Fuzz: parsed.Fuzz, Simulate: parsed.Simulate,
	}
	for _, parameter := range parsed.Parameters {
		fn.Parameters = append(fn.Parameters, ParameterAST(parameter))
	}
	for _, contract := range parsed.Contracts {
		fn.Contracts = append(fn.Contracts, ContractAST(contract))
	}
	for _, example := range parsed.Cases {
		fn.Cases = append(fn.Cases, CaseAST(example))
	}
	return fn
}
