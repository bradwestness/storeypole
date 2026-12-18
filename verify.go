package storeypole

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

// VerifyOptions configures the solver used to verify Go specifications.
type VerifyOptions struct {
	Z3 string // Path to Z3, or the executable name on PATH. Defaults to z3.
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
	groups := make(map[string][]specFile)
	bad := make(map[string]bool)
	for _, path := range selected {
		dir := filepath.Dir(path)
		spec, diagnostic := readSpec(path)
		if diagnostic != nil {
			report.fail(*diagnostic)
			bad[dir] = true
			continue
		}
		groups[dir] = append(groups[dir], specFile{path: path, spec: spec})
	}
	dirs := make([]string, 0, len(groups))
	for dir := range groups {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	for _, dir := range dirs {
		if !bad[dir] {
			verifyPackage(ctx, dir, groups[dir], options, &report)
		}
	}
	return report
}

func readSpec(path string) (specification, *Diagnostic) {
	input, err := os.ReadFile(path)
	if err != nil {
		return specification{}, &Diagnostic{Stage: "tool", Spec: display(path), Message: err.Error()}
	}
	spec, err := parse(bytes.NewReader(input))
	if err != nil {
		diagnostic := parseDiagnostic(err)
		diagnostic.Spec = display(path)
		return specification{}, &diagnostic
	}
	return spec, nil
}

func parseDiagnostic(err error) Diagnostic {
	text := err.Error()
	var line int
	if _, scanErr := fmt.Sscanf(text, "line %d:", &line); scanErr == nil {
		_, text, _ = strings.Cut(text, ": ")
	}
	return Diagnostic{Stage: "parse", Line: line, Message: text}
}

func verifyPackage(ctx context.Context, dir string, files []specFile, options VerifyOptions, report *Report) {
	pkg, ir, err := loadPackage(ctx, dir)
	if err != nil {
		report.fail(Diagnostic{Stage: "check", Spec: display(files[0].path), Message: err.Error()})
		return
	}
	if diagnostic := sourceEffects(pkg); diagnostic != nil {
		report.fail(*diagnostic)
		return
	}
	if manifest, err := ancestorManifest(pkg, dir); err != nil {
		report.fail(Diagnostic{Stage: "tool", Spec: display(files[0].path), Message: err.Error()})
		return
	} else if manifest != "" {
		report.fail(Diagnostic{Stage: "dependencies", Spec: display(manifest), Message: "Go directory manifests are unsupported"})
		return
	}
	entries, diagnostic := bind(pkg, ir, files)
	if diagnostic != nil {
		report.fail(*diagnostic)
		return
	}
	active := make(map[*ssa.Function]entry)
	for _, e := range entries {
		if failed := effects(e.impl, e.impl, e.allowAlloc, make(map[*ssa.Function]bool)); failed != nil {
			pos := pkg.Fset.PositionFor(failed.pos, false)
			d := e.diagnostic("capabilities", pos.Line, failed.err.Error())
			d.File = display(pos.Filename)
			report.fail(d)
			return
		}
		active[e.impl] = e
	}
	report.Summary.Specs += len(files)
	verifyEntries(ctx, entries, active, options, report)
}

func ancestorManifest(pkg *packages.Package, dir string) (string, error) {
	root := dir
	if pkg.Module != nil && pkg.Module.Dir != "" {
		root = filepath.Clean(pkg.Module.Dir)
	}
	for current := dir; ; current = filepath.Dir(current) {
		matches, err := filepath.Glob(filepath.Join(current, "_*.go.v.md"))
		if err != nil || len(matches) > 0 {
			if err != nil {
				return "", err
			}
			return matches[0], nil
		}
		if current == root || current == filepath.Dir(current) {
			return "", nil
		}
	}
}

func verifyEntries(ctx context.Context, entries []entry, active map[*ssa.Function]entry, options VerifyOptions, report *Report) {
	z3 := options.Z3
	if z3 == "" {
		z3 = "z3"
	}
	resolved, err := exec.LookPath(z3)
	if err != nil {
		report.fail(Diagnostic{Stage: "tool", Message: fmt.Sprintf("locate Z3: %v", err)})
		return
	}
	var proved []*proof
	for _, e := range entries {
		p, err := newProof(e, lowering{entries: active, stack: make(map[*ssa.Function]bool)}, resolved)
		if err != nil {
			report.fail(e.diagnostic("proof", e.line, err.Error()))
			return
		}
		diagnostic := p.verify(ctx)
		report.Summary.Proofs += p.proofs
		if diagnostic != nil {
			report.fail(*diagnostic)
			return
		}
		proved = append(proved, p)
	}
	for _, p := range proved {
		for _, row := range p.rows {
			if diagnostic := p.example(ctx, row); diagnostic != nil {
				report.fail(*diagnostic)
				return
			}
			report.Summary.Examples++
		}
	}
}
