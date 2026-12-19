package storeypole

import (
	"go/types"

	"golang.org/x/tools/go/ssa"
)

type goSymbol struct {
	pkg  string
	name string
}

type allowedImport struct {
	spec     string
	receiver string
}

type goLinks struct {
	targets map[goSymbol]entry
	allowed map[string]map[allowedImport]bool
}

func (links goLinks) resolve(source string, callee *ssa.Function) (entry, bool) {
	symbol, ok := calleeSymbol(callee)
	if !ok {
		return entry{}, false
	}
	target, known := links.targets[symbol]
	if !known {
		return entry{}, false
	}
	permitted := links.allowed[source]
	if permitted[allowedImport{spec: target.spec}] {
		return target, true
	}
	return target, target.receiver != "" && permitted[allowedImport{spec: target.spec, receiver: target.receiver}]
}

func calleeSymbol(callee *ssa.Function) (goSymbol, bool) {
	if callee == nil {
		return goSymbol{}, false
	}
	if recv := callee.Signature.Recv(); recv != nil {
		ty := types.Unalias(recv.Type())
		if ptr, ok := ty.(*types.Pointer); ok {
			ty = types.Unalias(ptr.Elem())
		}
		named, ok := ty.(*types.Named)
		if !ok || named.Obj().Pkg() == nil {
			return goSymbol{}, false
		}
		return goSymbol{pkg: named.Obj().Pkg().Path(), name: named.Obj().Name() + "::" + callee.Name()}, true
	}
	if callee.Pkg == nil {
		return goSymbol{}, false
	}
	return goSymbol{pkg: callee.Pkg.Pkg.Path(), name: callee.Name()}, true
}

func (w *dependencyWorkspace) goLinks(packages []*goVerification) goLinks {
	links := goLinks{targets: make(map[goSymbol]entry), allowed: w.goImports}
	for _, current := range packages {
		for _, e := range current.entries {
			if e.impl != nil {
				links.targets[goSymbol{pkg: current.pkg.PkgPath, name: e.name}] = e
			}
		}
	}
	return links
}
