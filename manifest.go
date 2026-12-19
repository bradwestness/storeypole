package storeypole

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/bradwestness/storeypole/internal/specfile"
)

type manifestCeiling struct {
	explicit     bool
	caps         capabilitySet
	denied       []string
	overflow     overflowMode
	instructions int
}

func (parent manifestCeiling) narrowPermissions(policy goPolicy) (manifestCeiling, error) {
	permission := policy.permissions
	next := parent
	next.denied = slices.Clone(parent.denied)
	switch permission.Mode {
	case "only":
		next.explicit = true
		next.caps = capabilities(permission.Capabilities)
	case "allow":
		next.explicit = true
		next.caps |= capabilities(permission.Capabilities)
	case "deny":
		next.explicit = true
	}
	for _, capName := range permission.Denied {
		if !slices.Contains(next.denied, capName) {
			next.denied = append(next.denied, capName)
		}
	}
	slices.Sort(next.denied)
	next.caps &^= capabilities(permission.Denied)
	if excess := next.caps &^ parent.caps; parent.explicit && excess != 0 {
		return next, fmt.Errorf("permission directive widens the ancestor ceiling by allowing %s", excess)
	}
	return next, nil
}

func parseManifest(r io.Reader) (specification, error) {
	doc, err := readDocument(r)
	if err != nil {
		return specification{}, err
	}
	spec, err := doc.preamble()
	if err != nil {
		return specification{}, err
	}
	if len(spec.constants) != 0 {
		return specification{}, doc.errorf("Go directory manifests do not define Constants")
	}
	spec.kind = "manifest"
	seen := make(map[string]bool)
	for doc.peek() != "" {
		if doc.peek() != "## Bindings" {
			return specification{}, doc.errorf("unsupported Go directory manifest section %q", doc.peek())
		}
		if _, err := doc.dependencySection(&spec.dependencies, seen); err != nil {
			return specification{}, err
		}
	}
	return spec, nil
}

func applyManifests(dir string, specs []specFile) *Diagnostic {
	paths, err := manifestPaths(dir)
	if err != nil {
		return &Diagnostic{Stage: "tool", Spec: display(dir), Message: err.Error()}
	}
	var ceiling manifestCeiling
	var inherited []bindingDecl
	for _, path := range paths {
		source, err := os.Open(path)
		if err != nil {
			return &Diagnostic{Stage: "tool", Spec: display(path), Message: err.Error()}
		}
		manifest, err := parseManifest(source)
		_ = source.Close()
		if err != nil {
			diagnostic := parseDiagnostic(err)
			diagnostic.Spec = display(path)
			return &diagnostic
		}
		next, diagnostic := ceiling.apply(path, manifest.policy)
		if diagnostic != nil {
			return diagnostic
		}
		for _, binding := range manifest.dependencies.bindings {
			binding.source = path
			inherited = append(inherited, binding)
		}
		ceiling = next
	}
	for i := range specs {
		specs[i].manifests = slices.Clone(paths)
		if diagnostic := ceiling.applyToSpec(&specs[i], inherited); diagnostic != nil {
			return diagnostic
		}
	}
	return nil
}

func (ceiling manifestCeiling) applyToSpec(file *specFile, inherited []bindingDecl) *Diagnostic {
	next, diagnostic := ceiling.apply(file.path, file.spec.policy)
	if diagnostic != nil {
		return diagnostic
	}
	file.caps = next.caps
	file.denied = next.denied
	file.overflow = next.overflow
	file.maxInstructions = next.instructions
	if file.overflow == "" {
		file.overflow = checkedOverflow
	}
	file.bindings = append(slices.Clone(inherited), file.spec.dependencies.bindings...)
	for i := range file.bindings {
		if file.bindings[i].source == "" {
			file.bindings[i].source = file.path
		}
	}
	if next.overflow != "" {
		for i := range file.spec.functions {
			file.spec.functions[i].overflow = next.overflow
		}
	}
	return nil
}

func (parent manifestCeiling) apply(path string, policy goPolicy) (manifestCeiling, *Diagnostic) {
	next, err := parent.narrowPermissions(policy)
	if err != nil {
		return next, &Diagnostic{Stage: "parse", Spec: display(path), Line: policy.line, Message: err.Error()}
	}
	if policy.overflow != "" {
		if parent.overflow != "" && parent.overflow != policy.overflow {
			return next, &Diagnostic{Stage: "parse", Spec: display(path), Line: policy.limitsLine,
				Message: fmt.Sprintf("overflow mode %s is incompatible with ancestor mode %s", policy.overflow, parent.overflow)}
		}
		next.overflow = policy.overflow
	}
	if policy.instructions != 0 {
		if !narrowerInstructions(policy.instructions, parent.instructions) {
			return next, &Diagnostic{Stage: "parse", Spec: display(path), Line: policy.instructionsLine,
				Message: fmt.Sprintf("instruction budget %d widens ancestor budget %d", policy.instructions, parent.instructions)}
		}
		next.instructions = policy.instructions
	}
	return next, nil
}

func manifestPaths(dir string) ([]string, error) {
	var paths []string
	for current := dir; ; current = filepath.Dir(current) {
		items, err := os.ReadDir(current)
		if err != nil {
			return nil, err
		}
		path, module, err := manifestInDirectory(current, items)
		if err != nil {
			return nil, err
		}
		if path != "" {
			paths = append(paths, path)
		}
		if module || current == filepath.Dir(current) {
			break
		}
	}
	slices.Reverse(paths)
	return paths, nil
}

func manifestInDirectory(dir string, items []os.DirEntry) (string, bool, error) {
	var path string
	var module bool
	for _, item := range items {
		switch {
		case item.Name() == "go.mod" && !item.IsDir():
			module = true
		case specfile.IsManifest(item.Name()):
			if path != "" {
				return "", false, fmt.Errorf("multiple Go directory manifests in %s", display(dir))
			}
			if !item.Type().IsRegular() {
				return "", false, fmt.Errorf("expected a regular Go directory manifest in %s", display(dir))
			}
			path = filepath.Join(dir, item.Name())
		}
	}
	return path, module, nil
}
