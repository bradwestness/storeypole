package syntax

// DocumentAST is a parsed VerifiedMark Core document.
type DocumentAST struct {
	Name          string
	Description   string
	Kind          string
	Permissions   PermissionAST
	Limits        LimitsAST
	Constants     []ConstantAST
	Invariants    []any
	Implements    []any
	Imports       []any
	Bindings      []any
	Functions     []FunctionAST
	StateMachines []any
	Sequences     []any
	Topology      string
	ExpectFailure map[string]string
	singleRunFuzz []Fuzz
}

// PermissionAST records the capability policy as written in the spec.
type PermissionAST struct {
	Mode         string
	Capabilities []string
	Denied       []string
}

func emptyPermissions() PermissionAST {
	return PermissionAST{Mode: "unspecified", Capabilities: []string{}}
}

// LimitsAST records the active arithmetic mode and other limit directives.
type LimitsAST struct {
	Overflow   string
	Directives map[string]string
}

// ConstantAST preserves the declared constant and source line.
type ConstantAST struct {
	Name string
	Raw  string
	Line int
}

// FunctionAST is a behavior declaration, its contracts, and its examples.
type FunctionAST struct {
	Description     string
	ParameterDocs   map[string]string
	Name            string
	Parameters      []ParameterAST
	Return          string
	Line            int
	UncheckedReason string
	Contracts       []ContractAST
	Examples        *ExampleAST
	Cases           []CaseAST
	Scenarios       []any
	Fuzz            []any
	Simulate        []any
}

// ParameterAST keeps a parameter's spec name and type spelling.
type ParameterAST struct {
	Name string
	Type string
}

// ContractAST preserves a precondition, postcondition, or guarded postcondition.
type ContractAST struct {
	Kind      string
	Condition string
	Expr      string
	Line      int
}

// ExampleAST preserves the table headers and original cell values.
type ExampleAST struct {
	Headers []string
	Rows    [][]string
}

// CaseAST preserves the label and original values of a named example.
type CaseAST struct {
	Label    string
	Bindings map[string]string
}

func newDocument(name string) *DocumentAST {
	return &DocumentAST{
		Name: name, Kind: "manifest", Permissions: emptyPermissions(),
		Limits:    LimitsAST{Overflow: "unbounded", Directives: map[string]string{}},
		Constants: []ConstantAST{}, Invariants: []any{}, Implements: []any{}, Imports: []any{}, Bindings: []any{},
		Functions: []FunctionAST{}, StateMachines: []any{}, Sequences: []any{},
	}
}
