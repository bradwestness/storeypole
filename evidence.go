package storeypole

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func (w *dependencyWorkspace) recordCheckedFiles(specPath string, paths []string) {
	seen := make(map[string]bool, len(w.checkedFiles[specPath]))
	for _, existing := range w.checkedFiles[specPath] {
		seen[existing] = true
	}
	for _, path := range paths {
		clean := filepath.Clean(path)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		w.checkedFiles[specPath] = append(w.checkedFiles[specPath], clean)
	}
}

func (w *dependencyWorkspace) populateEvidence(report *Report) {
	if len(w.selected) == 0 {
		return
	}
	paths := slices.Clone(w.selected)
	slices.Sort(paths)
	evidence := make([]VerificationEvidence, 0, len(paths))
	for _, path := range paths {
		file, ok := w.files[path]
		if !ok || file.digest == "" {
			continue
		}
		evidence = append(evidence, w.subjectEvidence(file))
	}
	if len(evidence) != 0 {
		report.Evidence = evidence
	}
}

func (w *dependencyWorkspace) subjectEvidence(file specFile) VerificationEvidence {
	overflow := string(file.overflow)
	if overflow == "" {
		overflow = string(checkedOverflow)
	}
	policy := EffectivePolicy{
		Permissions: EffectivePermissions{
			Mode:         "only",
			Capabilities: file.caps.names(),
			Denied:       slices.Clone(file.denied),
		},
		Overflow: overflow,
	}
	if file.maxInstructions > 0 {
		policy.Limits = map[string]string{"instructions": strconv.Itoa(file.maxInstructions)}
	}
	checkedInputs := w.collectCheckedInputs(file)
	eligible := file.spec.kind == "behavior" && file.spec.expectFailure == nil && !w.satisfiedNegative[file.path]
	return VerificationEvidence{
		Spec:            digestKey(file.path),
		SpecDigest:      file.digest,
		Core:            coreVersionID,
		Profile:         goProfileID,
		EffectivePolicy: policy,
		CheckedInputs:   checkedInputs,
		Eligible:        eligible,
	}
}

func (w *dependencyWorkspace) collectCheckedInputs(file specFile) map[string]string {
	inputs := make(map[string]string)
	add := func(path string) {
		if path == "" {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		inputs[digestKey(path)] = fmt.Sprintf("sha256:%x", sha256.Sum256(data))
	}
	for _, manifest := range file.manifests {
		add(manifest)
	}
	for _, src := range w.checkedFiles[file.path] {
		add(src)
	}
	if file.spec.kind != "interface" {
		paired := strings.TrimSuffix(file.path, ".v.md")
		if _, err := os.Stat(paired); err == nil {
			add(paired)
		}
	}
	return inputs
}
