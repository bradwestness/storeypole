package storeypole

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// VerifyOptions configures the solver and attestations used to verify Go specifications.
type VerifyOptions struct {
	Z3           string // Path to Z3, or the executable name on PATH. Defaults to z3.
	Attestations string // Optional VerifiedMark v0.2 attestation bundle file for foreign imports.
}

// Verify checks the packages selected by spec files or directories. Verification
// failures are returned as report data. The draft Go profile rejects procedures
// that it cannot type-check, analyze, or lower to a proof.
func Verify(ctx context.Context, paths []string, options VerifyOptions) Report {
	report := newReport()
	selected, err := findSpecs(paths)
	if err != nil {
		report.fail(Diagnostic{Stage: "tool", Message: err.Error()})
		return report
	}
	var bundle []byte
	if options.Attestations != "" {
		bundle, err = os.ReadFile(options.Attestations)
		if err != nil {
			report.fail(Diagnostic{Stage: "tool", Message: fmt.Sprintf("read attestations: %v", err)})
			return report
		}
	}
	workspace := newDependencies(selected, bundle)
	workspace.loadSelected(&report)
	if !report.Passed {
		return report
	}
	if d := workspace.resolve(&report); d != nil {
		report.fail(*d)
		return report
	}
	workspace.verify(ctx, options, &report)
	if report.Passed {
		workspace.populateDigests(&report)
		workspace.populateEvidence(&report)
	}
	return report
}

func checkInterfaceArtifact(file specFile) *Diagnostic {
	artifact := strings.TrimSuffix(file.path, ".v.md")
	if _, err := os.Lstat(artifact); !os.IsNotExist(err) {
		text := "interface must not have a paired Go implementation"
		if err != nil {
			text = err.Error()
		}
		return &Diagnostic{Stage: "check", Spec: display(file.path), File: display(artifact), Message: text}
	}
	return nil
}

func readSpec(path string) (specification, string, *Diagnostic) {
	spec, digest, err := readGoSpecWithDigest(path)
	if err != nil {
		diagnostic := parseDiagnostic(err)
		diagnostic.Spec = display(path)
		if diagnostic.Line == 0 {
			diagnostic.Stage = "tool"
		}
		return spec, digest, &diagnostic
	}
	return spec, digest, nil
}

func parseDiagnostic(err error) Diagnostic {
	text := err.Error()
	var line int
	if _, scanErr := fmt.Sscanf(text, "line %d:", &line); scanErr == nil {
		_, text, _ = strings.Cut(text, ": ")
	}
	return Diagnostic{Stage: "parse", Line: line, Message: text}
}
