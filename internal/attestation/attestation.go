// Package attestation validates VerifiedMark reports and content digests.
package attestation

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/zeebo/blake3"
)

const (
	reportV02SchemaID = "https://verifiedmark.westness.cc/schemas/verify-report.v0.2.schema.json"
	reportV03SchemaID = "https://verifiedmark.westness.cc/schemas/verify-report.v0.3.schema.json"
	reportV04SchemaID = "https://verifiedmark.westness.cc/schemas/verify-report.v0.4.schema.json"
	reportV05SchemaID = "https://verifiedmark.westness.cc/schemas/verify-report.v0.5.schema.json"
)

//go:embed verify-report.v0.2.schema.json
var reportV02SchemaJSON []byte

//go:embed verify-report.v0.3.schema.json
var reportV03SchemaJSON []byte

//go:embed verify-report.v0.4.schema.json
var reportV04SchemaJSON []byte

//go:embed verify-report.v0.5.schema.json
var reportV05SchemaJSON []byte

type reportSchemas struct {
	v02 *jsonschema.Schema
	v03 *jsonschema.Schema
	v04 *jsonschema.Schema
	v05 *jsonschema.Schema
}

var compiledSchemas = sync.OnceValues(func() (reportSchemas, error) {
	compiler := jsonschema.NewCompiler()
	for id, raw := range map[string][]byte{
		reportV02SchemaID: reportV02SchemaJSON,
		reportV03SchemaID: reportV03SchemaJSON,
		reportV04SchemaID: reportV04SchemaJSON,
		reportV05SchemaID: reportV05SchemaJSON,
	} {
		document, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return reportSchemas{}, err
		}
		if err := compiler.AddResource(id, document); err != nil {
			return reportSchemas{}, err
		}
	}
	v02, err := compiler.Compile(reportV02SchemaID)
	if err != nil {
		return reportSchemas{}, err
	}
	v03, err := compiler.Compile(reportV03SchemaID)
	if err != nil {
		return reportSchemas{}, err
	}
	v04, err := compiler.Compile(reportV04SchemaID)
	if err != nil {
		return reportSchemas{}, err
	}
	v05, err := compiler.Compile(reportV05SchemaID)
	if err != nil {
		return reportSchemas{}, err
	}
	return reportSchemas{v02: v02, v03: v03, v04: v04, v05: v05}, nil
})

type attestation struct {
	SchemaVersion string                     `json:"schema_version"`
	Summary       attestationSummary         `json:"summary"`
	Profile       string                     `json:"profile"`
	Passed        bool                       `json:"passed"`
	Stage         string                     `json:"stage"`
	Diagnostics   []attestationDiagnostic    `json:"diagnostics"`
	Reports       []attestation              `json:"reports"`
	Digests       map[string]string          `json:"digests"`
	Evidence      []evidenceRecord           `json:"evidence"`
	Extensions    map[string]json.RawMessage `json:"extensions"`
}

type attestationSummary struct {
	StubChecks *attestationCompleteness `json:"stub_checks"`
	Branches   *attestationCompleteness `json:"branch_coverage"`
	Mutants    *attestationCompleteness `json:"mutation_completeness"`
}

type attestationCompleteness struct {
	Count json.Number `json:"count"`
	Total json.Number `json:"total"`
}

type attestationDiagnostic struct {
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	EndLine  int    `json:"end_line"`
}

// Bundle is a validated passing VerifiedMark report, workspace report, or receipt list.
type Bundle struct {
	reports []attestation
}

type receiptEntry struct {
	Spec   string          `json:"spec"`
	Report json.RawMessage `json:"report"`
}

// ParseBundle validates data as a passing VerifiedMark v0.2 attestation bundle.
func ParseBundle(data []byte) (Bundle, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		return parseReceiptArray(trimmed)
	}
	report, err := parseVerificationReport(data)
	if err != nil {
		return Bundle{}, err
	}
	if err := report.validatePass(); err != nil {
		return Bundle{}, err
	}
	return Bundle{reports: []attestation{report}}, nil
}

func parseReceiptArray(data []byte) (Bundle, error) {
	var entries []receiptEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return Bundle{}, fmt.Errorf("invalid attestation receipt array: %w", err)
	}
	reports := make([]attestation, 0, len(entries))
	for _, entry := range entries {
		if len(entry.Report) == 0 {
			return Bundle{}, fmt.Errorf("attestation receipt entry is missing report")
		}
		report, err := parseVerificationReport(entry.Report)
		if err != nil {
			return Bundle{}, err
		}
		if err := report.validatePass(); err != nil {
			return Bundle{}, err
		}
		reports = append(reports, report)
	}
	return Bundle{reports: reports}, nil
}

// Check looks up source under profile and paths in order of preference.
// It reports (true, nil) on a matching digest, (false, err) when a matching key
// has a mismatched digest, and (false, nil) when none of paths are present.
func (b Bundle) Check(profile string, paths []string, source []byte) (bool, error) {
	return b.CheckArtifact(profile, paths, source, nil, nil)
}

// CheckArtifact verifies both the specification digest and (when artifactPaths
// is non-empty) a matching extensions.artifact_digests entry on the matched receipt.
func (b Bundle) CheckArtifact(profile string, paths []string, source []byte, artifactPaths []string, artifact []byte) (bool, error) {
	for _, report := range b.reports {
		matched, err := report.check(profile, paths, source, artifactPaths, artifact)
		if err != nil || matched {
			return matched, err
		}
	}
	return false, nil
}

// Verify checks that data attests to source under profile and one of the
// supplied report paths, in order of preference.
func Verify(data []byte, profile string, paths []string, source []byte) error {
	return VerifyArtifact(data, profile, paths, source, nil, nil)
}

// VerifyArtifact checks both specification and artifact digests in a sidecar receipt.
func VerifyArtifact(data []byte, profile string, paths []string, source []byte, artifactPaths []string, artifact []byte) error {
	bundle, err := ParseBundle(data)
	if err != nil {
		return err
	}
	matched, err := bundle.CheckArtifact(profile, paths, source, artifactPaths, artifact)
	if err != nil {
		return err
	}
	if !matched {
		return fmt.Errorf("attestation has no matching %s content digest", profile)
	}
	return nil
}

func parseVerificationReport(data []byte) (attestation, error) {
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return attestation{}, err
	}
	schemas, err := compiledSchemas()
	if err != nil {
		return attestation{}, err
	}
	schema := schemas.v05
	if obj, ok := document.(map[string]any); ok {
		switch obj["schema_version"] {
		case "verifiedmark-report/0.2":
			schema = schemas.v02
		case "verifiedmark-report/0.3":
			schema = schemas.v03
		case "verifiedmark-report/0.4":
			schema = schemas.v04
		case "verifiedmark-report/0.5":
			schema = schemas.v05
		}
	}
	if err := schema.Validate(document); err != nil {
		return attestation{}, fmt.Errorf("invalid VerifiedMark report: %w", err)
	}
	var report attestation
	if err := json.Unmarshal(data, &report); err != nil {
		return report, err
	}
	return report, report.validate()
}

func (r attestation) validate() error {
	if (r.Passed && r.Stage != "" && r.Stage != "ok") || (!r.Passed && r.Stage == "ok") {
		return fmt.Errorf("report stage disagrees with the verification verdict")
	}
	if err := r.validateDiagnostics(); err != nil {
		return err
	}
	if !validCompleteness(r.Summary.StubChecks) || !validCompleteness(r.Summary.Branches) || !validCompleteness(r.Summary.Mutants) {
		return fmt.Errorf("completeness count exceeds total")
	}
	for _, child := range r.Reports {
		if r.Passed && !child.Passed {
			return fmt.Errorf("passing workspace report includes a failed child")
		}
		if err := child.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (r attestation) validateDiagnostics() error {
	for _, d := range r.Diagnostics {
		if r.Passed && d.Severity != "warning" {
			return fmt.Errorf("passing report includes an error diagnostic")
		}
		if d.EndLine != 0 && d.EndLine < d.Line {
			return fmt.Errorf("report contains an invalid diagnostic span")
		}
	}
	return nil
}

func validCompleteness(metric *attestationCompleteness) bool {
	if metric == nil {
		return true
	}
	count, ok := new(big.Rat).SetString(metric.Count.String())
	total, valid := new(big.Rat).SetString(metric.Total.String())
	return ok && valid && count.Cmp(total) <= 0
}

func (r attestation) validatePass() error {
	if !r.Passed || (r.Stage != "" && r.Stage != "ok") {
		return fmt.Errorf("attestation reports a failed verification")
	}
	if r.SchemaVersion == "verifiedmark-report/0.2" {
		if partial, ok := r.Extensions["partial_conformance"]; ok && string(partial) != "false" {
			return fmt.Errorf("attestation reports partial conformance")
		}
	}
	for _, child := range r.Reports {
		if err := child.validatePass(); err != nil {
			return err
		}
	}
	return nil
}

func (r attestation) check(profile string, keys []string, source []byte, artifactKeys []string, artifact []byte) (bool, error) {
	if r.Profile == profile {
		for _, key := range keys {
			if digest, known := r.Digests[key]; known {
				if !matchesDigest(digest, source) {
					return false, fmt.Errorf("attestation digest mismatch for %s (%s)", key, profile)
				}
				if err := r.checkArtifactDigest(profile, artifactKeys, artifact); err != nil {
					return false, err
				}
				return true, nil
			}
		}
	}
	for _, child := range r.Reports {
		matched, err := child.check(profile, keys, source, artifactKeys, artifact)
		if err != nil || matched {
			return matched, err
		}
	}
	return false, nil
}

func (r attestation) checkArtifactDigest(profile string, artifactKeys []string, artifact []byte) error {
	if len(artifactKeys) == 0 {
		return nil
	}
	raw, ok := r.Extensions["artifact_digests"]
	if !ok {
		return fmt.Errorf("attestation missing artifact digest for %s (%s)", artifactKeys[0], profile)
	}
	var digests map[string]string
	if err := json.Unmarshal(raw, &digests); err != nil {
		return fmt.Errorf("invalid artifact digest map in attestation: %w", err)
	}
	for _, key := range artifactKeys {
		if digest, known := digests[key]; known {
			if matchesDigest(digest, artifact) {
				return nil
			}
			return fmt.Errorf("artifact digest mismatch for %s (%s)", key, profile)
		}
	}
	return fmt.Errorf("attestation missing artifact digest for %s (%s)", artifactKeys[0], profile)
}

func matchesDigest(digest string, source []byte) bool {
	kind, expected, _ := strings.Cut(digest, ":")
	switch kind {
	case "sha256":
		return fmt.Sprintf("%x", sha256.Sum256(source)) == expected
	case "blake3":
		return fmt.Sprintf("%x", blake3.Sum256(source)) == expected
	default:
		return false
	}
}
