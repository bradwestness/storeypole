package storeypole

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

func checkCapabilities(pkg *packages.Package, ir *ssa.Package, files []specFile, entries map[*ssa.Function]entry, links goLinks) *Diagnostic {
	if diagnostic := sourceEffects(pkg); diagnostic != nil {
		return diagnostic
	}
	paired := make(map[string]specFile, len(files))
	for _, file := range files {
		paired[strings.TrimSuffix(file.path, ".v.md")] = file
	}
	for _, file := range pkg.Syntax {
		path := pkg.Fset.PositionFor(file.Pos(), false).Filename
		if spec, ok := paired[path]; ok {
			if diagnostic := pairedEffects(pkg, ir, file, spec, entries, links); diagnostic != nil {
				return diagnostic
			}
		}
	}
	return nil
}

func pairedEffects(pkg *packages.Package, ir *ssa.Package, file *ast.File, spec specFile, entries map[*ssa.Function]entry, links goLinks) *Diagnostic {
	for _, decl := range file.Decls {
		var position token.Pos
		var target, message string
		switch item := decl.(type) {
		case *ast.FuncDecl:
			target = item.Name.Name
			position, message = functionEffects(pkg, ir, item, spec, entries, links)
		case *ast.GenDecl:
			position = initializerPosition(item)
			message = "package variable initializers in a paired Go file are outside the proof boundary"
		}
		if position.IsValid() {
			pos := pkg.Fset.PositionFor(position, false)
			return &Diagnostic{Stage: "capabilities", Spec: display(spec.path), File: display(pos.Filename),
				Target: target, Line: pos.Line, Message: message}
		}
	}
	return nil
}

func initializerPosition(decl *ast.GenDecl) token.Pos {
	if decl.Tok == token.VAR {
		for _, spec := range decl.Specs {
			if value, ok := spec.(*ast.ValueSpec); ok && len(value.Values) > 0 {
				return value.Pos()
			}
		}
	}
	return token.NoPos
}

func functionEffects(pkg *packages.Package, ir *ssa.Package, decl *ast.FuncDecl, spec specFile, entries map[*ssa.Function]entry, links goLinks) (token.Pos, string) {
	if decl.Name.Name == "init" {
		return decl.Pos(), "package init functions in a paired Go file are outside the proof boundary"
	}
	object, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func)
	if !ok {
		return decl.Pos(), "cannot identify implementation function"
	}
	fn := ir.Prog.FuncValue(object)
	if fn != nil {
		if _, isWasm := links.resolveWasm(fn); isWasm {
			return token.NoPos, ""
		}
	}
	if fn == nil || len(fn.Blocks) == 0 {
		return decl.Pos(), "implementation function has no inspectable body"
	}
	if decl.Recv != nil && object.Exported() && !isErrorMethod(object) {
		if e, declared := entries[fn]; !declared || e.spec != spec.path {
			return decl.Pos(), "exported method is missing a paired specification"
		}
	}
	analysis := effectAnalysis{caps: spec.caps, entries: entries, links: links, seen: make(map[*ssa.Function]bool)}
	if failure := analysis.function(fn, spec.path); failure != nil {
		return failure.pos, failure.err.Error()
	}
	return token.NoPos, ""
}
