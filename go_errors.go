package storeypole

import (
	"go/types"

	"golang.org/x/tools/go/ssa"
)

var goErrorInterface = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)

// implementsError reports whether ty is a concrete (non-interface) Go type
// implementing the predeclared error interface.
func implementsError(ty types.Type) bool {
	if ty == nil || matches(ty, "error") {
		return false
	}
	if _, isIface := ty.Underlying().(*types.Interface); isIface {
		return false
	}
	return types.Implements(ty, goErrorInterface)
}

func isPointerError(ty types.Type) bool {
	if !implementsError(ty) {
		return false
	}
	_, ok := ty.Underlying().(*types.Pointer)
	return ok
}

func isZeroSizedStruct(ty types.Type) bool {
	record, ok := ty.Underlying().(*types.Struct)
	return ok && record.NumFields() == 0
}

func errorAllocNeedsCap(node *ssa.Alloc) bool {
	if !node.Heap {
		return false
	}
	ptr, ok := node.Type().Underlying().(*types.Pointer)
	return !ok || !isZeroSizedStruct(ptr.Elem())
}

func isErrorMethod(fn *types.Func) bool {
	if fn == nil || fn.Name() != "Error" {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	return ok && sig.Recv() != nil && sig.Params().Len() == 0 &&
		sig.Results().Len() == 1 && matches(sig.Results().At(0).Type(), "string")
}

// Boxing any concrete Go value into error preserves its dynamic type, so the
// resulting error interface is always non-nil even when the concrete value is a typed nil.
func boxesError(node *ssa.MakeInterface) bool {
	return matches(node.Type(), "error") && implementsError(node.X.Type())
}

func sameNamedType(a, b *types.Named) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.Obj().Pkg() == nil || b.Obj().Pkg() == nil {
		return false
	}
	return a.Obj().Pkg().Path() == b.Obj().Pkg().Path() && a.Obj().Name() == b.Obj().Name()
}
