package storeypole

import (
	"slices"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type interfaceClaim struct {
	name, target string
	line         int
}

type bindingDecl struct {
	name, implementation string
	source               string
	line                 int
}

type specImport struct {
	path, alias string
	allow       []string
	line        int
}

type dependencySpec struct {
	implements   []interfaceClaim
	bindings     []bindingDecl
	imports      []specImport
	topology     string
	topologyLine int
}

func (d *document) dependencySection(deps *dependencySpec, seen map[string]bool) (bool, error) {
	head := strings.TrimPrefix(d.peek(), "## ")
	kind := strings.ToLower(head)
	if !slices.Contains([]string{"implements", "bindings", "imports", "topology"}, kind) {
		return false, nil
	}
	if seen[kind] {
		return true, d.errorf("duplicate %s section", kind)
	}
	seen[kind] = true
	body, err := d.subsection()
	if err != nil {
		return true, err
	}
	var model syntax.DocumentAST
	if kind == "topology" {
		if err := syntax.ReadDiagram(&model, body, kind, head); err != nil {
			return true, err
		}
		deps.topology, deps.topologyLine = model.Topology, body.Heading.Number
		return true, nil
	}
	if err := syntax.ReadDirectives(&model, body, kind); err != nil {
		return true, err
	}
	deps.capture(model)
	return true, nil
}

func (deps *dependencySpec) capture(model syntax.DocumentAST) {
	for _, raw := range model.Implements {
		item := raw.(map[string]any)
		target, _ := item["target"].(string)
		deps.implements = append(deps.implements, interfaceClaim{name: item["interface"].(string), target: target, line: item["line"].(int)})
	}
	for _, raw := range model.Bindings {
		item := raw.(map[string]any)
		deps.bindings = append(deps.bindings, bindingDecl{name: item["interface"].(string), implementation: item["implementation"].(string), line: item["line"].(int)})
	}
	for _, raw := range model.Imports {
		item := raw.(map[string]any)
		alias, _ := item["alias"].(string)
		caps, _ := item["allow"].([]string)
		deps.imports = append(deps.imports, specImport{path: item["path"].(string), alias: alias, allow: caps, line: item["line"].(int)})
	}
}

func (deps dependencySpec) render(model *DocumentAST) {
	for _, item := range deps.implements {
		data := map[string]any{"interface": item.name, "line": item.line}
		if item.target != "" {
			data["target"] = item.target
		}
		model.Implements = append(model.Implements, data)
	}
	for _, item := range deps.bindings {
		model.Bindings = append(model.Bindings, map[string]any{"interface": item.name, "implementation": item.implementation, "line": item.line})
	}
	for _, item := range deps.imports {
		data := map[string]any{"path": item.path, "line": item.line}
		if item.alias != "" {
			data["alias"] = item.alias
		}
		if len(item.allow) != 0 {
			data["allow"] = item.allow
		}
		model.Imports = append(model.Imports, data)
	}
	model.Topology = deps.topology
}
