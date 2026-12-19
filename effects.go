package storeypole

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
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

type effectAnalysis struct {
	caps    capabilitySet
	entries map[*ssa.Function]entry
	links   goLinks
	seen    map[*ssa.Function]bool
}

func (a effectAnalysis) function(fn *ssa.Function, source string) *effectError {
	if a.seen[fn] {
		return nil
	}
	a.seen[fn] = true
	if own, ok := a.entries[fn]; ok {
		source = own.spec
	}
	for _, block := range fn.Blocks {
		for _, instruction := range block.Instrs {
			if err := a.instruction(instruction, fn, source); err != nil {
				if !err.pos.IsValid() {
					err.pos = fn.Pos()
				}
				return err
			}
		}
	}
	return nil
}

func (a effectAnalysis) instruction(inst ssa.Instruction, fn *ssa.Function, source string) *effectError {
	if d := a.globalEffect(inst); d != nil {
		return d
	}
	switch node := inst.(type) {
	case *ssa.Call:
		return a.call(node, fn, source)
	case *ssa.Index, *ssa.IndexAddr, *ssa.Field, *ssa.FieldAddr, *ssa.Store:
		// Unsupported index types are rejected by symbolic lowering.
	case *ssa.Alloc:
		if node.Heap {
			return a.allocEffect(node)
		}
	case *ssa.Convert:
		return a.conversionEffect(node)
	case *ssa.MakeInterface:
		return a.makeInterfaceEffect(node)
	case *ssa.Panic:
		return panicEffect(node)
	case *ssa.ChangeInterface:
		return readerInterfaceEffect(node.X, node.Pos())
	case *ssa.UnOp:
		return unaryEffect(node)
	case *ssa.If, *ssa.Jump, *ssa.Return, *ssa.Phi, *ssa.BinOp, *ssa.ChangeType, *ssa.Extract:
	default:
		return &effectError{inst.Pos(), fmt.Errorf("SSA instruction %T has unsupported effects or semantics", inst)}
	}
	return nil
}

func (a effectAnalysis) globalEffect(inst ssa.Instruction) *effectError {
	if load, ok := inst.(*ssa.UnOp); ok && load.Op == token.MUL && isStdout(load.X) {
		if a.caps&capIO == 0 {
			return &effectError{inst.Pos(), fmt.Errorf("os.Stdout requires io permission")}
		}
		return nil
	}
	for _, operand := range inst.Operands(nil) {
		if operand == nil {
			continue
		}
		if global, ok := (*operand).(*ssa.Global); ok {
			return &effectError{inst.Pos(), fmt.Errorf("mutable global %s is outside the proof boundary", global.Name())}
		}
	}
	return nil
}

func (a effectAnalysis) allocEffect(node *ssa.Alloc) *effectError {
	if isPointerError(node.Type()) {
		if errorAllocNeedsCap(node) && a.caps&capAlloc == 0 {
			return &effectError{node.Pos(), fmt.Errorf("error allocation requires alloc permission")}
		}
		return nil
	}
	if isWaitGroupPointer(node.Type()) {
		if a.caps&capAsync == 0 {
			return &effectError{node.Pos(), fmt.Errorf("sync.WaitGroup requires async permission")}
		}
		return nil
	}
	if ptr, ok := node.Type().Underlying().(*types.Pointer); ok && recordForType(a.entries, ptr.Elem()) != nil {
		return nil
	}
	return &effectError{node.Pos(), fmt.Errorf("unsupported Go heap allocation")}
}

func (a effectAnalysis) conversionEffect(node *ssa.Convert) *effectError {
	from, _ := scalarType(node.X.Type())
	to, _ := scalarType(node.Type())
	if isByteSequence(from) && isByteSequence(to) && from != to && a.caps&capAlloc == 0 {
		return &effectError{node.Pos(), fmt.Errorf("string and bytes conversion requires alloc permission")}
	}
	return nil
}

func unaryEffect(node *ssa.UnOp) *effectError {
	switch node.Op {
	case token.NOT, token.SUB, token.XOR:
		return nil
	case token.MUL:
		if isStdout(node.X) {
			return nil
		}
		switch input := node.X.(type) {
		case *ssa.Alloc, *ssa.FieldAddr, *ssa.Parameter:
			return nil
		case *ssa.IndexAddr:
			if isByteSlice(input.X.Type()) {
				return nil
			}
		}
	}
	return &effectError{node.Pos(), fmt.Errorf("operation %s can read memory or has unsupported effects", node.Op)}
}

func (a effectAnalysis) call(node *ssa.Call, current *ssa.Function, source string) *effectError {
	call := node.Common()
	if goStringPrimitive(call) != "" || (isErrorNew(call) && a.caps&capAlloc != 0) {
		return nil
	}
	if host := goHostPrimitive(call); host.kind != "" {
		return a.hostCallEffect(node, host, source)
	}
	callee := call.StaticCallee()
	if callee == nil {
		return &effectError{node.Pos(), fmt.Errorf("dynamic or built-in call %s is unsupported", call.Description())}
	}
	if wasmTarget, ok := a.links.resolveWasm(callee); ok {
		return a.checkCalleeCaps(node.Pos(), wasmTarget.entry.name, wasmTarget.entry.caps)
	}
	return a.staticCallEffect(node, current, callee, source)
}

func (a effectAnalysis) hostCallEffect(node *ssa.Call, host hostPrimitive, source string) *effectError {
	if host.cap&^a.caps != 0 {
		return &effectError{node.Pos(), fmt.Errorf("call to %s requires %s permission", node.Common().Description(), host.cap)}
	}
	if host.kind == "async_wg_go" {
		return a.waitGroupGoEffect(node, source)
	}
	return nil
}

func (a effectAnalysis) staticCallEffect(node *ssa.Call, current, callee *ssa.Function, source string) *effectError {
	if callee.Pkg != current.Pkg {
		if target, ok := a.links.resolve(source, callee); ok {
			callee = target.impl
		}
	}
	if (callee.Pkg != current.Pkg && !hasImplementation(a.entries, callee)) || len(callee.Blocks) == 0 || len(callee.FreeVars) != 0 {
		return &effectError{node.Pos(), fmt.Errorf("call to %s has an unmodeled effect or requires a permission", callee)}
	}
	if target, ok := a.entries[callee]; ok {
		if err := a.checkCalleeCaps(node.Pos(), target.name, target.caps); err != nil {
			return err
		}
	}
	return a.function(callee, source)
}

func (a effectAnalysis) checkCalleeCaps(pos token.Pos, name string, caps capabilitySet) *effectError {
	if excess := caps &^ a.caps; excess != 0 {
		return &effectError{pos, fmt.Errorf("call to %s widens the caller's permissions by allowing %s", name, excess)}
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

func hasImplementation(entries map[*ssa.Function]entry, fn *ssa.Function) bool {
	_, verified := entries[fn]
	return verified
}

func (a effectAnalysis) waitGroupGoEffect(node *ssa.Call, source string) *effectError {
	args := node.Common().Args
	if len(args) != 2 {
		return &effectError{node.Pos(), fmt.Errorf("WaitGroup.Go requires a task function")}
	}
	taskFn, ok := args[1].(*ssa.Function)
	if !ok || len(taskFn.Params) != 0 || len(taskFn.FreeVars) != 0 || len(taskFn.Blocks) == 0 {
		return &effectError{node.Pos(), fmt.Errorf("WaitGroup.Go models only static zero-argument package functions")}
	}
	return a.function(taskFn, source)
}

func (a effectAnalysis) makeInterfaceEffect(node *ssa.MakeInterface) *effectError {
	if boxesError(node) {
		if !isPointerError(node.X.Type()) && !isZeroSizedStruct(node.X.Type()) && a.caps&capAlloc == 0 {
			return &effectError{node.Pos(), fmt.Errorf("boxing non-pointer error requires alloc permission")}
		}
		return nil
	}
	if isModeledPanicInterface(node) {
		return nil
	}
	return readerInterfaceEffect(node.X, node.Pos())
}

func panicEffect(node *ssa.Panic) *effectError {
	if isModeledPanic(node) {
		return nil
	}
	return &effectError{node.Pos(), fmt.Errorf("panic must supply a modeled string fault")}
}

func readerInterfaceEffect(input ssa.Value, position token.Pos) *effectError {
	if streamInterfaceType(input.Type()) {
		return nil
	}
	return &effectError{position, fmt.Errorf("unsupported Go interface conversion")}
}
