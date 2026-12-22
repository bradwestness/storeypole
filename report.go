package storeypole

import "runtime/debug"

const (
	coreVersionID       = "verifiedmark-core/0.5"
	goProfileID         = "verifiedmark-go/0.4"
	reportSchemaVersion = "verifiedmark-report/0.5"
	astSchemaVersion    = "verifiedmark-ast/0.5"
)

var toolVersion = moduleVersion()

// Report is the VerifiedMark v0.3 machine-readable result for the supported Go checks.
type Report struct {
	SchemaVersion string                 `json:"schema_version"`
	Profile       string                 `json:"profile"`
	Tool          ToolIdentity           `json:"tool"`
	Passed        bool                   `json:"passed"`
	Stage         string                 `json:"stage"`
	Message       string                 `json:"message"`
	Summary       Summary                `json:"summary"`
	Diagnostics   []Diagnostic           `json:"diagnostics"`
	Digests       map[string]string      `json:"digests,omitempty"`
	Evidence      []VerificationEvidence `json:"evidence,omitempty"`
	Extensions    map[string]any         `json:"extensions"`
}

// VerificationEvidence records per-subject federation evidence (SPEC.md §10.4).
type VerificationEvidence struct {
	Spec            string            `json:"spec"`
	SpecDigest      string            `json:"spec_digest"`
	Core            string            `json:"core"`
	Profile         string            `json:"profile"`
	EffectivePolicy EffectivePolicy   `json:"effective_policy"`
	CheckedInputs   map[string]string `json:"checked_inputs"`
	Artifact        *ArtifactBinding  `json:"artifact,omitempty"`
	Eligible        bool              `json:"eligible"`
}

// EffectivePolicy records resolved permissions, overflow mode, and limits.
type EffectivePolicy struct {
	Permissions EffectivePermissions `json:"permissions"`
	Overflow    string               `json:"overflow"`
	Limits      map[string]string    `json:"limits,omitempty"`
}

// EffectivePermissions records the resolved capability boundary.
type EffectivePermissions struct {
	Mode         string   `json:"mode"`
	Capabilities []string `json:"capabilities"`
	Denied       []string `json:"denied,omitempty"`
}

// ArtifactBinding identifies an executable artifact and its ABI.
type ArtifactBinding struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
	ABI    string `json:"abi"`
}

// ToolIdentity identifies the verifier that produced a report.
type ToolIdentity struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// CompletenessMetric reports a deterministic completeness ratio (count <= total).
type CompletenessMetric struct {
	Count int `json:"count"`
	Total int `json:"total"`
}

// Summary counts completed work in the current invocation.
type Summary struct {
	Specs            int                 `json:"specs_checked"`
	Proofs           int                 `json:"proofs_proved"`
	StateMachines    int                 `json:"state_machines_verified,omitempty"`
	FuzzRuns         int                 `json:"fuzz_runs,omitempty"`
	Simulations      int                 `json:"simulations_run,omitempty"`
	Examples         int                 `json:"examples_checked"`
	UncheckedExports int                 `json:"unchecked_exports,omitempty"`
	StubChecks       *CompletenessMetric `json:"stub_checks,omitempty"`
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
	Inputs  map[string]any    `json:"inputs,omitempty"`
	Expect  any               `json:"expected,omitempty"`
	Actual  any               `json:"actual,omitempty"`
}

func newReport() Report {
	return Report{
		SchemaVersion: reportSchemaVersion, Profile: goProfileID,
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
	return "0.5.0-dev"
}

func (r *Report) fail(d Diagnostic) {
	d.Severity = "error"
	if r.Passed {
		r.Passed, r.Stage, r.Message = false, d.Stage, d.Message
	}
	r.Diagnostics = append(r.Diagnostics, d)
}
