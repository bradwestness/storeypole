package storeypole

import (
	"context"
	"fmt"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

type specFile struct {
	path string
	spec specification
}

type entry struct {
	function
	spec       string
	allowAlloc bool
	impl       *ssa.Function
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
		path = filepath.FromSlash(path)
		path = strings.TrimSuffix(path, string(filepath.Separator)+"...")
		if path == "..." {
			path = "."
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(absolute)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			if err := walkSpecs(absolute, seen); err != nil {
				return nil, err
			}
			continue
		}
		if !isSpec(info.Name()) {
			return nil, fmt.Errorf("%s: expected a .go.v.md spec or directory", display(absolute))
		}
		peers, err := filepath.Glob(filepath.Join(filepath.Dir(absolute), "*.go.v.md"))
		if err != nil {
			return nil, err
		}
		for _, peer := range peers {
			if isSpec(filepath.Base(peer)) {
				seen[peer] = true
			}
		}
	}
	result := make([]string, 0, len(seen))
	for path := range seen {
		result = append(result, path)
	}
	slices.Sort(result)
	if len(result) == 0 {
		return nil, fmt.Errorf("no .go.v.md specs found")
	}
	return result, nil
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
		if !item.IsDir() && isSpec(name) {
			seen[path] = true
		}
		return nil
	})
}

func isSpec(name string) bool {
	return !strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".go.v.md")
}

func loadPackage(ctx context.Context, dir string) (*packages.Package, *ssa.Package, error) {
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.LoadSyntax | packages.NeedModule, Dir: dir, Context: ctx,
	}, ".")
	if err != nil {
		return nil, nil, err
	}
	if len(pkgs) != 1 {
		return nil, nil, fmt.Errorf("expected one Go package in %s", display(dir))
	}
	pkg := pkgs[0]
	if len(pkg.Errors) != 0 {
		return nil, nil, pkg.Errors[0]
	}
	if pkg.Types == nil || pkg.IllTyped {
		return nil, nil, fmt.Errorf("unable to type-check package %s", pkg.PkgPath)
	}
	prog, ir := ssautil.Packages(pkgs, 0)
	if ir[0] == nil {
		return nil, nil, fmt.Errorf("unable to build SSA for package %s", pkg.PkgPath)
	}
	prog.Build()
	return pkg, ir[0], nil
}

func bind(pkg *packages.Package, ir *ssa.Package, specs []specFile) ([]entry, *Diagnostic) {
	var bound []entry
	seen := make(map[string]bool)
	for _, file := range specs {
		for _, fn := range file.spec.functions {
			e := entry{function: fn, spec: file.path, allowAlloc: file.spec.capability == "alloc", impl: ir.Func(fn.name)}
			if err := bindingError(e, pkg, seen); err != nil {
				d := e.diagnostic("export", fn.line, err.Error())
				return nil, &d
			}
			seen[fn.name] = true
			bound = append(bound, e)
		}
	}
	for _, name := range pkg.Types.Scope().Names() {
		if object, ok := pkg.Types.Scope().Lookup(name).(*types.Func); ok && object.Exported() && !seen[name] {
			pos := pkg.Fset.PositionFor(object.Pos(), false)
			return nil, &Diagnostic{Stage: "export", File: display(pos.Filename), Line: pos.Line,
				Target: name, Message: "exported package function is missing a specification"}
		}
	}
	return bound, nil
}

func bindingError(e entry, pkg *packages.Package, seen map[string]bool) error {
	if !token.IsExported(e.name) {
		return fmt.Errorf("Go behavior %s must bind to an exported function", e.name)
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
	sig := e.impl.Signature
	if sig.Variadic() || sig.TypeParams().Len() != 0 || sig.Params().Len() != len(e.params) {
		return fmt.Errorf("signature of %s does not match the declared fixed parameters", e.name)
	}
	for i, p := range e.params {
		if !matches(sig.Params().At(i).Type(), p.goType) {
			return fmt.Errorf("parameter %s is %s, expected %s", p.name, sig.Params().At(i).Type(), p.goType)
		}
	}
	results := e.resultTypes()
	if sig.Results().Len() != len(results) {
		return fmt.Errorf("expected %d return values for %s", len(results), e.name)
	}
	for i, ty := range results {
		if !matches(sig.Results().At(i).Type(), ty) {
			return fmt.Errorf("return value %d is %s, expected %s", i+1, sig.Results().At(i).Type(), ty)
		}
	}
	return nil
}

func matches(actual types.Type, want string) bool {
	return types.Identical(actual, types.Universe.Lookup(want).Type())
}

func (fn function) resultTypes() []string {
	if fn.withError {
		return []string{fn.result, "error"}
	}
	return []string{fn.result}
}
