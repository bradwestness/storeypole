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

const reportSchemaID = "https://verifiedmark.westness.cc/schemas/verify-report.v0.2.schema.json"

//go:embed verify-report.v0.2.schema.json
var reportSchemaJSON []byte

var attestationSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	compiler := jsonschema.NewCompiler()
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(reportSchemaJSON))
	if err != nil {
		return nil, err
	}
	if err := compiler.AddResource(reportSchemaID, document); err != nil {
		return nil, err
	}
	return compiler.Compile(reportSchemaID)
})

type attestation struct {
	Summary     attestationSummary         `json:"summary"`
	Profile     string                     `json:"profile"`
	Passed      bool                       `json:"passed"`
	Stage       string                     `json:"stage"`
	Diagnostics []attestationDiagnostic    `json:"diagnostics"`
	Reports     []attestation              `json:"reports"`
	Digests     map[string]string          `json:"digests"`
	Extensions  map[string]json.RawMessage `json:"extensions"`
}

type attestationSummary struct {
	Branches *attestationCompleteness `json:"branch_coverage"`
	Mutants  *attestationCompleteness `json:"mutation_completeness"`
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

// Verify checks that data attests to source under profile and one of the
// supplied report paths, in order of preference.
func Verify(data []byte, profile string, paths []string, source []byte) error {
	report, err := parseVerificationReport(data)
	if err != nil {
		return err
	}
	if err := report.validatePass(); err != nil {
		return err
	}
	if !report.includes(profile, paths, source) {
		return fmt.Errorf("attestation has no matching %s content digest", profile)
	}
	return nil
}

func parseVerificationReport(data []byte) (attestation, error) {
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return attestation{}, err
	}
	schema, err := attestationSchema()
	if err != nil {
		return attestation{}, err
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
	if !validCompleteness(r.Summary.Branches) || !validCompleteness(r.Summary.Mutants) {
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
	if partial, ok := r.Extensions["partial_conformance"]; ok && string(partial) != "false" {
		return fmt.Errorf("attestation reports partial conformance")
	}
	for _, child := range r.Reports {
		if err := child.validatePass(); err != nil {
			return err
		}
	}
	return nil
}

func (r attestation) includes(profile string, keys []string, source []byte) bool {
	if r.Profile == profile {
		for _, key := range keys {
			if digest, known := r.Digests[key]; known {
				return matchesDigest(digest, source)
			}
		}
	}
	for _, child := range r.Reports {
		if child.includes(profile, keys, source) {
			return true
		}
	}
	return false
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
