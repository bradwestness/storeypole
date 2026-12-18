package storeypole

import "golang.org/x/tools/go/ssa"

type goSymbol struct {
	pkg  string
	name string
}

type goLinks struct {
	targets map[goSymbol]entry
	allowed map[string]map[string]bool
}

func (links goLinks) resolve(source string, callee *ssa.Function) (entry, bool) {
	if callee == nil || callee.Pkg == nil || callee.Signature.Recv() != nil {
		return entry{}, false
	}
	target, known := links.targets[goSymbol{pkg: callee.Pkg.Pkg.Path(), name: callee.Name()}]
	return target, known && links.allowed[source][target.spec]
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
