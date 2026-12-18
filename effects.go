package storeypole

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

func sourceEffects(pkg *packages.Package) *Diagnostic {
	for _, path := range pkg.GoFiles {
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, parser.ParseComments)
		if err != nil {
			return &Diagnostic{Stage: "tool", File: display(path), Message: err.Error()}
		}
		if note := unsafeSource(file); note != nil {
			return &Diagnostic{Stage: "capabilities", File: display(path), Line: set.Position(note.Pos()).Line,
				Message: "cgo, linker and WebAssembly import directives are outside the Go proof boundary"}
		}
	}
	return nil
}

func unsafeSource(file *ast.File) ast.Node {
	for _, imp := range file.Imports {
		if imp.Path.Value == `"C"` {
			return imp
		}
	}
	for _, group := range file.Comments {
		for _, comment := range group.List {
			for _, prefix := range []string{"//go:linkname", "//go:cgo_", "//go:wasmimport"} {
				if strings.HasPrefix(comment.Text, prefix) {
					return comment
				}
			}
		}
	}
	return nil
}

type effectError struct {
	pos token.Pos
	err error
}

func effects(fn, root *ssa.Function, allowAlloc bool, seen map[*ssa.Function]bool) *effectError {
	if seen[fn] {
		return nil
	}
	seen[fn] = true
	for _, block := range fn.Blocks {
		for _, instruction := range block.Instrs {
			if err := instructionEffect(instruction, root, allowAlloc, seen); err != nil {
				if !err.pos.IsValid() {
					err.pos = fn.Pos()
				}
				return err
			}
		}
	}
	return nil
}

func instructionEffect(inst ssa.Instruction, root *ssa.Function, allowAlloc bool, seen map[*ssa.Function]bool) *effectError {
	for _, operand := range inst.Operands(nil) {
		if operand != nil {
			if global, ok := (*operand).(*ssa.Global); ok {
				return &effectError{inst.Pos(), fmt.Errorf("mutable global %s is outside the proof boundary", global.Name())}
			}
		}
	}
	switch node := inst.(type) {
	case *ssa.Call:
		callee := node.Common().StaticCallee()
		if isErrorNew(node.Common()) && allowAlloc {
			return nil
		}
		if callee == nil {
			return &effectError{inst.Pos(), fmt.Errorf("dynamic or built-in call %s is unsupported", node.Common().Description())}
		}
		if callee.Pkg != root.Pkg || len(callee.Blocks) == 0 || len(callee.FreeVars) != 0 {
			return &effectError{inst.Pos(), fmt.Errorf("call to %s has an unmodeled effect or requires a permission", callee)}
		}
		return effects(callee, root, allowAlloc, seen)
	case *ssa.UnOp:
		if node.Op != token.NOT && node.Op != token.SUB {
			return &effectError{inst.Pos(), fmt.Errorf("operation %s can read memory or has unsupported effects", node.Op)}
		}
	case *ssa.If, *ssa.Jump, *ssa.Return, *ssa.Phi, *ssa.BinOp, *ssa.Convert, *ssa.ChangeType, *ssa.Extract:
	default:
		return &effectError{inst.Pos(), fmt.Errorf("SSA instruction %T has unsupported effects or semantics", inst)}
	}
	return nil
}

func isErrorNew(call *ssa.CallCommon) bool {
	fn := call.StaticCallee()
	if fn == nil || fn.Pkg == nil || fn.Pkg.Pkg.Path() != "errors" || fn.Name() != "New" || len(call.Args) != 1 {
		return false
	}
	literal, ok := call.Args[0].(*ssa.Const)
	return ok && literal.Value != nil && literal.Value.Kind() == constant.String
}
