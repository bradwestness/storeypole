package storeypole

import (
	"bufio"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type dependencyWorkspace struct {
	fset              *token.FileSet
	attestations      []byte
	satisfiedNegative map[string]bool
	files             map[string]specFile
	foreign           map[string]specFile
	selected          []string
	catalogs          map[string]map[string][]string
	refinements       map[string][]refinementRequest
	importGraph       map[string][]dependencyEdge
	goImports         map[string]map[allowedImport]bool
	checkedFiles      map[string][]string
	sequenceTargets   map[sequenceKey]map[string]string
	wasmModules       map[string]*wasmModuleBinding
	wasmImports       map[string]map[string]*wasmModuleBinding
}

type dependencyEdge struct {
	target string
	name   string
	line   int
	caps   capabilitySet
}

func newDependencies(selected []string, attestations []byte) *dependencyWorkspace {
	return &dependencyWorkspace{
		fset: token.NewFileSet(), attestations: attestations, satisfiedNegative: make(map[string]bool),
		files: make(map[string]specFile), foreign: make(map[string]specFile), selected: slices.Clone(selected),
		catalogs:    make(map[string]map[string][]string),
		refinements: make(map[string][]refinementRequest), importGraph: make(map[string][]dependencyEdge), goImports: make(map[string]map[allowedImport]bool),
		checkedFiles: make(map[string][]string), sequenceTargets: make(map[sequenceKey]map[string]string),
		wasmModules: make(map[string]*wasmModuleBinding), wasmImports: make(map[string]map[string]*wasmModuleBinding),
	}
}

func (w *dependencyWorkspace) load(path string) (specFile, *Diagnostic) {
	if cached, ok := w.files[path]; ok {
		return cached, nil
	}
	spec, digest, diagnostic := readSpec(path)
	if diagnostic != nil {
		return specFile{path: path, digest: digest, spec: spec}, diagnostic
	}
	files := []specFile{{path: path, digest: digest, spec: spec}}
	if d := applyManifests(filepath.Dir(path), files); d != nil {
		return files[0], d
	}
	file := files[0]
	w.files[path] = file
	return file, nil
}

func (w *dependencyWorkspace) populateDigests(report *Report) {
	if len(w.selected) == 0 {
		return
	}
	digests := make(map[string]string, len(w.selected))
	for _, path := range w.selected {
		if file, ok := w.files[path]; ok && file.digest != "" {
			digests[digestKey(path)] = file.digest
		}
	}
	if len(digests) != 0 {
		report.Digests = digests
	}
}

func digestKey(path string) string {
	if cwd, err := os.Getwd(); err == nil && isWithin(cwd, path) {
		if rel, err := filepath.Rel(cwd, path); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	if root := dependencyRoot(filepath.Dir(path)); isWithin(root, path) {
		if rel, err := filepath.Rel(root, path); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.Base(path)
}

func (w *dependencyWorkspace) loadSelected(report *Report) {
	for _, path := range w.selected {
		if file, d := w.load(path); d != nil {
			if file.spec.expectFailure.matches(d) {
				w.files[path], w.satisfiedNegative[path] = file, true
				report.Summary.Specs++
			} else {
				report.fail(*d)
			}
		}
	}
}

func (w *dependencyWorkspace) resolve(report *Report) *Diagnostic {
	visited := make(map[string]bool)
	for i := 0; i < len(w.selected); i++ {
		path := w.selected[i]
		if visited[path] || w.satisfiedNegative[path] {
			continue
		}
		visited[path] = true
		file, d := w.load(path)
		if d != nil {
			return d
		}
		before := len(w.selected)
		if d := w.resolveFile(file); d != nil {
			if file.spec.expectFailure.matches(d) {
				w.satisfiedNegative[path] = true
				delete(w.importGraph, path)
				delete(w.goImports, path)
				w.selected = w.selected[:before]
				report.Summary.Specs++
				continue
			}
			return d
		}
	}
	return w.checkTopologyAndCycles(report)
}

func (w *dependencyWorkspace) resolveFile(file specFile) *Diagnostic {
	for _, claim := range file.spec.dependencies.implements {
		iface, d := w.named(file.path, claim.name, "interface", claim.line)
		if d != nil {
			return d
		}
		if d := w.refinement(file, iface, claim.target, file.path, claim.line); d != nil {
			return d
		}
	}
	for _, binding := range file.bindings {
		if d := w.resolveBinding(binding); d != nil {
			return d
		}
	}
	for _, spec := range file.spec.dependencies.imports {
		if d := w.resolveImport(file, spec); d != nil {
			return d
		}
	}
	return w.resolveSequences(file)
}

func (w *dependencyWorkspace) resolveBinding(binding bindingDecl) *Diagnostic {
	iface, d := w.named(binding.source, binding.name, "interface", binding.line)
	if d != nil {
		return d
	}
	module, receiverName := bindingImplementation(binding.implementation)
	impl, d := w.named(binding.source, module, "behavior", binding.line)
	if d != nil {
		return d
	}
	if impl.spec.expectFailure != nil {
		return dependencyDiagnostic(binding.source, binding.line, fmt.Sprintf("cannot bind negative specimen %s with ## Expect Failure", impl.spec.name))
	}
	return w.refinement(impl, iface, receiverName, binding.source, binding.line)
}

func (w *dependencyWorkspace) refinement(impl, iface specFile, receiver, source string, line int) *Diagnostic {
	if excess := impl.caps &^ iface.caps; excess != 0 {
		return dependencyDiagnostic(source, line, fmt.Sprintf("%s widens %s permissions by allowing %s", impl.spec.name, iface.spec.name, excess))
	}
	if impl.overflow != iface.overflow {
		return dependencyDiagnostic(source, line, fmt.Sprintf("%s and %s use incompatible overflow modes", impl.spec.name, iface.spec.name))
	}
	if !narrowerInstructions(impl.maxInstructions, iface.maxInstructions) {
		return dependencyDiagnostic(source, line, fmt.Sprintf("%s widens %s instruction budget", impl.spec.name, iface.spec.name))
	}
	for _, registered := range w.refinements[impl.path] {
		if registered.iface.path == iface.path && registered.receiver == receiver {
			return nil
		}
	}
	w.refinements[impl.path] = append(w.refinements[impl.path], refinementRequest{iface: iface, receiver: receiver})
	return nil
}

func (w *dependencyWorkspace) named(source, name, kind string, line int) (specFile, *Diagnostic) {
	root := dependencyRoot(filepath.Dir(source))
	index, err := w.catalog(root)
	if err != nil {
		return specFile{}, dependencyDiagnostic(source, line, err.Error())
	}
	paths := index[name]
	if len(paths) != 1 {
		return specFile{}, dependencyDiagnostic(source, line, fmt.Sprintf("expected one Go %s specification named %s, found %d", kind, name, len(paths)))
	}
	target, d := w.load(paths[0])
	if d != nil {
		return specFile{}, d
	}
	if target.spec.kind != kind {
		return specFile{}, dependencyDiagnostic(source, line, fmt.Sprintf("%s resolves to %s, expected %s", name, target.spec.kind, kind))
	}
	if d := w.selectPath(target.path); d != nil {
		return specFile{}, d
	}
	return target, nil
}

func (w *dependencyWorkspace) selectPath(path string) *Diagnostic {
	if slices.Contains(w.selected, path) {
		return nil
	}
	paths, err := findSpecs([]string{path})
	if err != nil {
		return dependencyDiagnostic(path, 0, err.Error())
	}
	for _, peer := range paths {
		if !slices.Contains(w.selected, peer) {
			w.selected = append(w.selected, peer)
		}
	}
	return nil
}

func (w *dependencyWorkspace) catalog(root string) (map[string][]string, error) {
	if index, ok := w.catalogs[root]; ok {
		return index, nil
	}
	paths := make(map[string]bool)
	if err := walkSpecs(root, paths); err != nil {
		return nil, err
	}
	index := make(map[string][]string)
	for path := range paths {
		if title := specTitle(path); title != "" {
			index[title] = append(index[title], path)
		}
	}
	w.catalogs[root] = index
	return index, nil
}

func specTitle(path string) string {
	source, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = source.Close() }()
	scanner := bufio.NewScanner(source)
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		if line != "" {
			if titlePattern.MatchString(line) {
				return strings.TrimPrefix(line, "# ")
			}
			return ""
		}
	}
	return ""
}

func dependencyRoot(dir string) string {
	workspace := os.Getenv("GOWORK")
	if filepath.IsAbs(workspace) && isWithin(filepath.Dir(workspace), dir) {
		return filepath.Dir(workspace)
	}
	module := ""
	for path := dir; ; path = filepath.Dir(path) {
		if os.Getenv("GOWORK") != "off" {
			if _, err := os.Stat(filepath.Join(path, "go.work")); err == nil {
				return path
			}
		}
		if module == "" {
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				module = path
			}
		}
		if path == filepath.Dir(path) {
			break
		}
	}
	if module != "" {
		return module
	}
	return dir
}

func dependencyDiagnostic(path string, line int, message string) *Diagnostic {
	return &Diagnostic{Stage: "dependencies", Spec: display(path), Line: line, Message: message}
}

func bindingImplementation(target string) (string, string) {
	module, receiver, _ := strings.Cut(target, "::")
	return module, receiver
}
