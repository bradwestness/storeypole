package storeypole

import (
	"context"
	"fmt"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bradwestness/storeypole/internal/specfile"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

type specFile struct {
	maxInstructions int
	path            string
	digest          string
	spec            specification
	caps            capabilitySet
	denied          []string
	manifests       []string
	overflow        overflowMode
	bindings        []bindingDecl
}

type entry struct {
	maxInstructions int
	native          bool
	function
	spec           string
	caps           capabilitySet
	impl           *ssa.Function
	expectedFaults map[string]bool
}

func (e entry) diagnostic(stage string, line int, message string) Diagnostic {
	return Diagnostic{Stage: stage, Spec: display(e.spec), Target: e.name, Line: line, Message: message}
}

func display(path string) string {
	if cwd, err := os.Getwd(); err == nil {
		if relative, err := filepath.Rel(cwd, path); err == nil {
			return filepath.ToSlash(relative)
		}
	}
	return filepath.ToSlash(path)
}

func findSpecs(paths []string) ([]string, error) {
	seen := make(map[string]bool)
	for _, path := range paths {
		if err := collectSpecs(path, seen); err != nil {
			return nil, err
		}
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("no .go.v.md specs found")
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

func collectSpecs(path string, seen map[string]bool) error {
	path = filepath.FromSlash(path)
	path = strings.TrimSuffix(path, string(filepath.Separator)+"...")
	if path == "..." {
		path = "."
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return walkSpecs(absolute, seen)
	}
	if !specfile.IsLeaf(info.Name()) {
		return fmt.Errorf("%s: expected a .go.v.md spec or directory", display(absolute))
	}
	peers, err := filepath.Glob(filepath.Join(filepath.Dir(absolute), "*.go.v.md"))
	if err != nil {
		return err
	}
	for _, peer := range peers {
		if specfile.IsLeaf(filepath.Base(peer)) {
			seen[peer] = true
		}
	}
	return nil
}

func walkSpecs(dir string, seen map[string]bool) error {
	return filepath.WalkDir(dir, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := item.Name()
		if item.IsDir() && path != dir && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "vendor" || name == "testdata") {
			return filepath.SkipDir
		}
		if !item.IsDir() && specfile.IsLeaf(name) {
			seen[path] = true
		}
		return nil
	})
}

func loadPackage(ctx context.Context, dir string, fset *token.FileSet) (*packages.Package, *ssa.Package, error) {
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.LoadSyntax | packages.NeedModule, Dir: dir, Context: ctx, Fset: fset,
	}, ".")
	if err != nil {
		return nil, nil, err
	}
	if len(pkgs) != 1 {
		return nil, nil, fmt.Errorf("expected one Go package in %s", display(dir))
	}
	return createSSA(pkgs[0])
}

func packageEntries(ir *ssa.Package, specs []specFile, enums map[string]*enumDefinition, records map[string]*recordDefinition) ([]entry, map[*ssa.Function]entry) {
	var entries []entry
	active := make(map[*ssa.Function]entry)
	for _, file := range specs {
		faults := specExpectedFaults(file)
		for i, fn := range file.spec.functions {
			fn.enums, fn.records = enums, records
			if i == 0 {
				fn.workloads.sequences = append(slices.Clone(fn.workloads.sequences), file.spec.sequences...)
				fn.workloads.machines = append(slices.Clone(fn.workloads.machines), file.spec.machines...)
			}
			e := entry{maxInstructions: file.maxInstructions, native: file.spec.kind == "tests", function: fn, spec: file.path, caps: file.caps, impl: implementationFunction(ir, fn), expectedFaults: faults[fn.name]}
			entries = append(entries, e)
			if e.impl != nil {
				active[e.impl] = e
			}
		}
	}
	return entries, active
}

func checkExports(pkg *packages.Package, entries []entry, excluded map[string]bool) *Diagnostic {
	seen := make(map[string]bool)
	for _, e := range entries {
		if err := bindingError(e, pkg, seen); err != nil {
			d := e.diagnostic("export", e.line, err.Error())
			return &d
		}
		seen[e.name] = true
	}
	for _, name := range pkg.Types.Scope().Names() {
		if object, ok := pkg.Types.Scope().Lookup(name).(*types.Func); ok && object.Exported() && !seen[name] {
			pos := pkg.Fset.PositionFor(object.Pos(), false)
			if excluded[filepath.Clean(pos.Filename)] {
				continue
			}
			return &Diagnostic{Stage: "export", File: display(pos.Filename), Line: pos.Line,
				Target: name, Message: "exported package function is missing a specification"}
		}
	}
	return nil
}

func checkPairedExports(pkg *packages.Package, entries []entry, specPath string) *Diagnostic {
	seen := make(map[string]bool)
	for _, e := range entries {
		if err := bindingError(e, pkg, seen); err != nil {
			d := e.diagnostic("export", e.line, err.Error())
			return &d
		}
		seen[e.name] = true
	}
	paired := filepath.Clean(strings.TrimSuffix(specPath, ".v.md"))
	for _, name := range pkg.Types.Scope().Names() {
		if object, ok := pkg.Types.Scope().Lookup(name).(*types.Func); ok && object.Exported() && !seen[name] {
			pos := pkg.Fset.PositionFor(object.Pos(), false)
			if filepath.Clean(pos.Filename) == paired {
				return &Diagnostic{Stage: "export", Spec: display(specPath), File: display(pos.Filename), Line: pos.Line,
					Target: name, Message: "exported package function is missing a specification"}
			}
		}
	}
	return nil
}

func bindingError(e entry, pkg *packages.Package, seen map[string]bool) error {
	if !e.native && !token.IsExported(e.method) {
		return fmt.Errorf("behavior %s must bind to an exported Go function", e.name)
	}
	if seen[e.name] {
		return fmt.Errorf("duplicate package binding for %s", e.name)
	}
	if e.impl == nil || len(e.impl.Blocks) == 0 {
		return fmt.Errorf("missing implementation of %s in the active build", e.name)
	}
	position := pkg.Fset.PositionFor(e.impl.Pos(), false)
	if filepath.Clean(position.Filename) != strings.TrimSuffix(e.spec, ".v.md") {
		return fmt.Errorf("%s is declared in %s instead of its paired Go file", e.name, display(position.Filename))
	}
	return checkSignature(e, pkg.Types)
}

func checkSignature(e entry, pkg *types.Package) error {
	sig := e.impl.Signature
	receiver := 0
	if e.receiver != "" {
		if sig.Recv() == nil || !matchesSpecType(pkg, sig.Recv().Type(), e.params[0].goType) {
			return fmt.Errorf("receiver of %s does not match the declared type", e.name)
		}
		receiver = 1
	}
	if sig.Variadic() || sig.TypeParams().Len() != 0 || sig.Params().Len()+receiver != len(e.params) {
		return fmt.Errorf("signature of %s does not match the declared fixed parameters", e.name)
	}
	for i, p := range e.params[receiver:] {
		if !matchesSpecType(pkg, sig.Params().At(i).Type(), p.goType) {
			return fmt.Errorf("parameter %s is %s, expected %s", p.name, sig.Params().At(i).Type(), p.goType)
		}
	}
	results := e.resultTypes()
	if sig.Results().Len() != len(results) {
		return fmt.Errorf("expected %d return values for %s", len(results), e.name)
	}
	for i, ty := range results {
		if !matchesSpecType(pkg, sig.Results().At(i).Type(), ty) {
			return fmt.Errorf("return value %d is %s, expected %s", i+1, sig.Results().At(i).Type(), ty)
		}
	}
	if e.hasNamedTypes() {
		return e.typedNamedCheck()
	}
	return nil
}

func matchesSpecType(pkg *types.Package, actual types.Type, want string) bool {
	if name, pointer := strings.CutPrefix(want, "*"); pointer {
		value, ok := actual.(*types.Pointer)
		return ok && matchesSpecType(pkg, value.Elem(), name)
	}
	if namedGoType(want) {
		object, ok := pkg.Scope().Lookup(want).(*types.TypeName)
		return ok && types.Identical(actual, object.Type())
	}
	return matches(actual, want)
}

func matches(actual types.Type, want string) bool {
	if want == "[]byte" {
		return types.Identical(actual, types.NewSlice(types.Typ[types.Byte]))
	}
	object := types.Universe.Lookup(want)
	return object != nil && types.Identical(actual, object.Type())
}

func (fn function) resultTypes() []string {
	if fn.surface == "unit" {
		return nil
	}
	if fn.withError {
		return []string{fn.result, "error"}
	}
	return []string{fn.result}
}
