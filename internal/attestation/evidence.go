package attestation

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// EvidenceCheck specifies the consumer-side expectations for a Core 0.3 foreign import receipt.
type EvidenceCheck struct {
	Core          string
	Profile       string
	SpecKeys      []string
	SpecBytes     []byte
	Overflow      string
	AllowedCaps   []string
	ReadInput     func(relPath string) ([]byte, error)
	RequireWasm   bool
	ArtifactKeys  []string
	ArtifactBytes []byte
	AllowedABIs   []string
}

type evidenceRecord struct {
	Spec            string            `json:"spec"`
	SpecDigest      string            `json:"spec_digest"`
	Core            string            `json:"core"`
	Profile         string            `json:"profile"`
	EffectivePolicy effectivePolicy   `json:"effective_policy"`
	CheckedInputs   map[string]string `json:"checked_inputs"`
	Artifact        *artifactBinding  `json:"artifact"`
	Eligible        bool              `json:"eligible"`
}

type effectivePolicy struct {
	Permissions effectivePermissions `json:"permissions"`
	Overflow    string               `json:"overflow"`
	Limits      map[string]string    `json:"limits"`
}

type effectivePermissions struct {
	Mode         string   `json:"mode"`
	Capabilities []string `json:"capabilities"`
	Denied       []string `json:"denied"`
}

type artifactBinding struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
	ABI    string `json:"abi"`
}

type matchedEvidence struct {
	report attestation
	record evidenceRecord
}

// CheckEvidence validates a verifiedmark-report/0.3 evidence[] record in the bundle.
// It returns (true, nil) on a valid unique match, (false, err) on an invalid or ambiguous
// match, and (false, nil) when no report in the bundle mentions any of req.SpecKeys.
func (b Bundle) CheckEvidence(req EvidenceCheck) (bool, error) {
	var matches []matchedEvidence
	legacyMatch := false
	for _, report := range b.reports {
		report.collectEvidence(req.SpecKeys, &matches, &legacyMatch)
	}
	if len(matches) == 0 {
		if legacyMatch {
			return false, fmt.Errorf("attestation for %s lacks verifiedmark-report/0.3 evidence[]", req.SpecKeys[0])
		}
		return false, nil
	}
	if len(matches) > 1 {
		return false, fmt.Errorf("ambiguous attestation evidence for %s (%d entries)", req.SpecKeys[0], len(matches))
	}
	if err := validateMatchedEvidence(matches[0], req); err != nil {
		return false, err
	}
	return true, nil
}

// VerifyEvidence validates a standalone sidecar or bundle against req.
func VerifyEvidence(data []byte, req EvidenceCheck) error {
	bundle, err := ParseBundle(data)
	if err != nil {
		return err
	}
	matched, err := bundle.CheckEvidence(req)
	if err != nil {
		return err
	}
	if !matched {
		return fmt.Errorf("attestation has no matching %s evidence for %s", req.Profile, req.SpecKeys[0])
	}
	return nil
}

func (r attestation) collectEvidence(keys []string, matches *[]matchedEvidence, legacy *bool) {
	if r.SchemaVersion == "verifiedmark-report/0.5" || r.SchemaVersion == "verifiedmark-report/0.4" || r.SchemaVersion == "verifiedmark-report/0.3" {
		for _, item := range r.Evidence {
			if slices.Contains(keys, item.Spec) {
				*matches = append(*matches, matchedEvidence{report: r, record: item})
			}
		}
	} else {
		for _, key := range keys {
			if _, ok := r.Digests[key]; ok {
				*legacy = true
				break
			}
		}
	}
	for _, child := range r.Reports {
		child.collectEvidence(keys, matches, legacy)
	}
}

func validateMatchedEvidence(match matchedEvidence, req EvidenceCheck) error {
	ev := match.record
	if !ev.Eligible {
		return fmt.Errorf("attestation evidence for %s is not eligible for federation", ev.Spec)
	}
	if ev.Core != req.Core && ev.Core != "verifiedmark-core/0.4" && ev.Core != "verifiedmark-core/0.3" {
		return fmt.Errorf("attestation evidence core %q does not match %q", ev.Core, req.Core)
	}
	if !strings.HasPrefix(ev.Profile, req.Profile) || (match.report.Profile != "" && match.report.Profile != ev.Profile) {
		return fmt.Errorf("attestation evidence profile %q does not match %q", ev.Profile, req.Profile)
	}
	if !matchesDigest(ev.SpecDigest, req.SpecBytes) {
		return fmt.Errorf("attestation spec_digest mismatch for %s (%s)", ev.Spec, req.Profile)
	}
	if err := validateEvidencePolicy(ev, req); err != nil {
		return err
	}
	if err := validateCheckedInputs(ev, req); err != nil {
		return err
	}
	return validateEvidenceArtifact(ev, req)
}

func validateEvidencePolicy(ev evidenceRecord, req EvidenceCheck) error {
	if ev.EffectivePolicy.Overflow != req.Overflow {
		return fmt.Errorf("attestation effective_policy.overflow %q is incompatible with %q", ev.EffectivePolicy.Overflow, req.Overflow)
	}
	perms := ev.EffectivePolicy.Permissions
	if perms.Mode == "unspecified" && len(perms.Capabilities) == 0 {
		return fmt.Errorf("attestation effective_policy.permissions is unspecified for %s", ev.Spec)
	}
	for _, capName := range perms.Capabilities {
		if capName == "pure" || slices.Contains(perms.Denied, capName) {
			continue
		}
		if !slices.Contains(req.AllowedCaps, capName) {
			return fmt.Errorf("attestation effective_policy capability %q exceeds consumer permission ceiling", capName)
		}
	}
	return nil
}

func validateCheckedInputs(ev evidenceRecord, req EvidenceCheck) error {
	if len(ev.CheckedInputs) == 0 {
		return fmt.Errorf("attestation evidence for %s has empty checked_inputs", ev.Spec)
	}
	if req.ReadInput == nil {
		return fmt.Errorf("attestation checked_inputs reader is unavailable")
	}
	for _, path := range slices.Sorted(maps.Keys(ev.CheckedInputs)) {
		data, err := req.ReadInput(path)
		if err != nil {
			return fmt.Errorf("attestation checked_input %q: %w", path, err)
		}
		if !matchesDigest(ev.CheckedInputs[path], data) {
			return fmt.Errorf("attestation checked_input digest mismatch for %q", path)
		}
	}
	return nil
}

func validateEvidenceArtifact(ev evidenceRecord, req EvidenceCheck) error {
	if !req.RequireWasm {
		return nil
	}
	if ev.Artifact == nil {
		return fmt.Errorf("attestation missing artifact digest for %s (%s)", req.ArtifactKeys[0], req.Profile)
	}
	if !slices.Contains(req.ArtifactKeys, ev.Artifact.Path) {
		return fmt.Errorf("attestation artifact path %q does not match %s", ev.Artifact.Path, req.ArtifactKeys[0])
	}
	if !matchesDigest(ev.Artifact.Digest, req.ArtifactBytes) {
		return fmt.Errorf("artifact digest mismatch for %s (%s)", ev.Artifact.Path, req.Profile)
	}
	if !slices.Contains(req.AllowedABIs, ev.Artifact.ABI) {
		return fmt.Errorf("unsupported wasm artifact ABI %q for %s", ev.Artifact.ABI, ev.Artifact.Path)
	}
	return nil
}
