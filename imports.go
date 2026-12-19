package storeypole

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bradwestness/storeypole/internal/specfile"
	"github.com/bradwestness/storeypole/internal/syntax"
)

func (w *dependencyWorkspace) resolveImport(file specFile, importSpec specImport) *Diagnostic {
	root := dependencyRoot(filepath.Dir(file.path))
	targetPath, err := confinedImport(root, file.path, importSpec.path)
	if err != nil {
		return dependencyDiagnostic(file.path, importSpec.line, err.Error())
	}
	if !specfile.IsLeaf(filepath.Base(targetPath)) {
		return w.resolveForeign(file, importSpec, root, targetPath)
	}
	target, diagnostic := w.load(targetPath)
	if diagnostic != nil {
		return diagnostic
	}
	if target.spec.expectFailure != nil {
		return dependencyDiagnostic(file.path, importSpec.line, fmt.Sprintf("cannot import negative specimen %s with ## Expect Failure", target.spec.name))
	}
	if !narrowerInstructions(target.maxInstructions, file.maxInstructions) {
		return dependencyDiagnostic(file.path, importSpec.line, fmt.Sprintf("import %s widens the instruction budget", target.spec.name))
	}
	impl := allowedImport{spec: target.path}
	if target.spec.kind == "interface" {
		bound, diagnostic := w.requireBinding(file, target, importSpec.line)
		if diagnostic != nil {
			return diagnostic
		}
		impl = bound
	}
	if diagnostic := w.addImportEdge(file, target.path, target.spec.name, target.caps, importSpec); diagnostic != nil {
		return diagnostic
	}
	if w.goImports[file.path] == nil {
		w.goImports[file.path] = make(map[allowedImport]bool)
	}
	w.goImports[file.path][impl] = true
	return w.selectPath(target.path)
}

func confinedImport(root, source, relative string) (string, error) {
	if !syntax.SafePath(relative, true) {
		return "", fmt.Errorf("unsafe import path %q", relative)
	}
	relative = filepath.FromSlash(strings.ReplaceAll(relative, "\\", "/"))
	target := filepath.Join(filepath.Dir(source), relative)
	if !isWithin(root, target) {
		return "", fmt.Errorf("import path escapes the workspace: %s", relative)
	}
	target, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("resolve import %q: %w", relative, err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if !isWithin(resolvedRoot, target) {
		return "", fmt.Errorf("import path escapes the workspace: %s", relative)
	}
	if !strings.HasSuffix(target, ".v.md") {
		return "", fmt.Errorf("import must resolve to a VerifiedMark specification")
	}
	return target, nil
}

func (w *dependencyWorkspace) requireBinding(file, iface specFile, line int) (allowedImport, *Diagnostic) {
	for i := len(file.bindings) - 1; i >= 0; i-- {
		binding := file.bindings[i]
		if iface.spec.name == binding.name {
			if d := w.resolveBinding(binding); d != nil {
				return allowedImport{}, d
			}
			module, receiver := bindingImplementation(binding.implementation)
			target, d := w.named(binding.source, module, "behavior", binding.line)
			if d != nil {
				return allowedImport{}, d
			}
			if target.spec.expectFailure != nil {
				return allowedImport{}, dependencyDiagnostic(binding.source, binding.line, fmt.Sprintf("cannot bind negative specimen %s with ## Expect Failure", target.spec.name))
			}
			return allowedImport{spec: target.path, receiver: receiver}, nil
		}
	}
	return allowedImport{}, dependencyDiagnostic(file.path, line, fmt.Sprintf("unbound interface %s", iface.spec.name))
}

func (w *dependencyWorkspace) addImportEdge(file specFile, path, name string, caps capabilitySet, spec specImport) *Diagnostic {
	effective := file.caps
	if spec.allow != nil {
		effective &= capabilities(spec.allow)
	}
	if excess := caps &^ effective; excess != 0 {
		return dependencyDiagnostic(file.path, spec.line, fmt.Sprintf("import %s exceeds its permission ceiling by allowing %s", name, excess))
	}
	for _, existing := range w.importGraph[file.path] {
		if existing.target == path {
			return dependencyDiagnostic(file.path, spec.line, fmt.Sprintf("duplicate import of %s", name))
		}
	}
	w.importGraph[file.path] = append(w.importGraph[file.path], dependencyEdge{target: path, name: name, caps: caps, line: spec.line})
	return nil
}

func readConfinedFile(root, target string) ([]byte, error) {
	if !isWithin(root, target) {
		return nil, fmt.Errorf("file escapes the workspace")
	}
	name, err := filepath.Rel(root, target)
	if err != nil {
		return nil, err
	}
	source, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = source.Close() }()
	info, err := source.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular workspace file")
	}
	return source.ReadFile(name)
}
