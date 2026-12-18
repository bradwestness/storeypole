package storeypole

import (
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/ssa"
)

func splitGoMethod(name string) (string, string) {
	receiver, method, qualified := strings.Cut(name, "::")
	if !qualified {
		return "", name
	}
	return receiver, method
}

func validFunctionName(name string) bool {
	receiver, method := splitGoMethod(name)
	return token.IsIdentifier(method) && method != "_" && (receiver == "" || namedGoType(receiver))
}

func implementationFunction(ir *ssa.Package, fn function) *ssa.Function {
	if fn.receiver == "" {
		return ir.Func(fn.name)
	}
	object, ok := ir.Pkg.Scope().Lookup(fn.receiver).(*types.TypeName)
	if !ok {
		return nil
	}
	selection := types.NewMethodSet(types.NewPointer(object.Type())).Lookup(ir.Pkg, fn.method)
	if selection == nil {
		return nil
	}
	method, ok := selection.Obj().(*types.Func)
	if !ok {
		return nil
	}
	return ir.Prog.FuncValue(method)
}

func goCallee(fn function) (callee, testName string) {
	if fn.receiver == "" {
		return fn.name, fn.name
	}
	receiver := fn.receiver
	if fn.params[0].mut {
		receiver = "(*" + receiver + ")"
	}
	return receiver + "." + fn.method, fn.receiver + "_" + fn.method
}
