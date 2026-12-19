package storeypole

import "runtime/debug"

const goProfileID = "verifiedmark-go/0.1"

var toolVersion = moduleVersion()

// Report is the VerifiedMark v0.2 machine-readable result for the supported Go checks.
type Report struct {
	SchemaVersion string            `json:"schema_version"`
	Profile       string            `json:"profile"`
	Tool          ToolIdentity      `json:"tool"`
	Passed        bool              `json:"passed"`
	Stage         string            `json:"stage"`
	Message       string            `json:"message"`
	Summary       Summary           `json:"summary"`
	Diagnostics   []Diagnostic      `json:"diagnostics"`
	Digests       map[string]string `json:"digests,omitempty"`
	Extensions    map[string]any    `json:"extensions"`
}

// ToolIdentity identifies the verifier that produced a report.
type ToolIdentity struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Summary counts completed work in the current invocation.
type Summary struct {
	Specs         int `json:"specs_checked"`
	Proofs        int `json:"proofs_proved"`
	StateMachines int `json:"state_machines_verified,omitempty"`
	FuzzRuns      int `json:"fuzz_runs,omitempty"`
	Simulations   int `json:"simulations_run,omitempty"`
	Examples      int `json:"examples_checked"`
}

// Diagnostic identifies a failed verification stage and its source location.
type Diagnostic struct {
	Stage    string   `json:"stage"`
	Severity string   `json:"severity"`
	Spec     string   `json:"spec,omitempty"`
	File     string   `json:"file,omitempty"`
	Target   string   `json:"target,omitempty"`
	Line     int      `json:"line,omitempty"`
	Message  string   `json:"message"`
	Witness  *Witness `json:"witness,omitempty"`
}

// Witness decodes a satisfiable proof query into Go-level scalar values.
type Witness struct {
	Kind    string            `json:"kind"`
	Seed    *uint64           `json:"seed,omitempty"`
	Aliases map[string]string `json:"aliases,omitempty"`
	Inputs  map[string]any    `json:"inputs"`
	Expect  any               `json:"expected,omitempty"`
	Actual  any               `json:"actual,omitempty"`
}

func newReport() Report {
	return Report{
		SchemaVersion: "verifiedmark-report/0.2", Profile: goProfileID,
		Tool: ToolIdentity{Name: "storeypole", Version: toolVersion}, Passed: true,
		Stage: "ok", Message: "Supported Go profile checks passed.",
		Diagnostics: []Diagnostic{}, Extensions: map[string]any{"partial_conformance": true},
	}
}

func moduleVersion() string {
	const modulePath = "github.com/bradwestness/storeypole"
	if build, ok := debug.ReadBuildInfo(); ok {
		if build.Main.Path == modulePath && build.Main.Version != "(devel)" && build.Main.Version != "" {
			return build.Main.Version
		}
		for _, dep := range build.Deps {
			if dep.Path == modulePath && dep.Replace == nil && dep.Version != "" {
				return dep.Version
			}
		}
	}
	return "0.1.2-dev"
}

func (r *Report) fail(d Diagnostic) {
	d.Severity = "error"
	if r.Passed {
		r.Passed, r.Stage, r.Message = false, d.Stage, d.Message
	}
	r.Diagnostics = append(r.Diagnostics, d)
}
