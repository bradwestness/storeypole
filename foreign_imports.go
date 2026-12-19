package storeypole

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bradwestness/storeypole/internal/attestation"
	"github.com/bradwestness/storeypole/internal/specfile"
	"github.com/bradwestness/storeypole/internal/syntax"
)

func (w *dependencyWorkspace) resolveForeign(importer specFile, spec specImport, root, target string) *Diagnostic {
	if cached, known := w.foreign[target]; known {
		if mod := w.wasmModules[target]; mod != nil {
			w.registerWasmImport(importer.path, spec, mod)
		}
		return w.addImportEdge(importer, target, cached.spec.name, cached.caps, spec)
	}
	profile := foreignProfile(target)
	if profile == "" {
		return dependencyDiagnostic(importer.path, spec.line, fmt.Sprintf("unknown foreign profile for %s", display(target)))
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return dependencyDiagnostic(importer.path, spec.line, err.Error())
	}
	file, d := w.loadForeignSpec(importer, spec, root, target, profile)
	if d != nil {
		return d
	}
	w.foreign[target] = file
	if d := w.addImportEdge(importer, target, file.spec.name, file.caps, spec); d != nil {
		return d
	}
	return w.resolveForeignChildren(file, root, target)
}

func (w *dependencyWorkspace) loadForeignSpec(importer specFile, spec specImport, root, target, profile string) (specFile, *Diagnostic) {
	source, err := readConfinedFile(root, target)
	if err != nil {
		return specFile{}, dependencyDiagnostic(importer.path, spec.line, err.Error())
	}
	model, err := syntax.Parse(bytes.NewReader(source))
	if err != nil {
		return specFile{}, dependencyDiagnostic(importer.path, spec.line, fmt.Sprintf("foreign specification %s: %v", display(target), err))
	}
	if err := foreignBoundary(model); err != nil {
		return specFile{}, dependencyDiagnostic(importer.path, spec.line, err.Error())
	}
	caps, err := foreignPermissions(root, target, PermissionAST(model.Permissions))
	if err != nil {
		return specFile{}, dependencyDiagnostic(importer.path, spec.line, err.Error())
	}
	if d := w.verifyForeignAttestation(importer, spec, root, target, profile, source, model, caps); d != nil {
		return specFile{}, d
	}
	file := specFile{path: target, spec: specification{name: model.Name, kind: model.Kind}, caps: caps}
	file.spec.dependencies.capture(*model)
	return file, nil
}

func (w *dependencyWorkspace) verifyForeignAttestation(importer specFile, spec specImport, root, target, profile string, source []byte, model *syntax.DocumentAST, caps capabilitySet) *Diagnostic {
	check := foreignEvidenceCheck(importer, spec, root, target, profile, source)
	if profile == "verifiedmark-wasm/0.3" {
		binding, err := resolveWasmModule(root, target, check, model, caps, importer.overflow, w.attestations)
		if err != nil {
			return dependencyDiagnostic(importer.path, spec.line, err.Error())
		}
		w.wasmModules[target] = binding
		w.registerWasmImport(importer.path, spec, binding)
		return nil
	}
	if err := verifyAttestation(root, target, check, w.attestations); err != nil {
		return dependencyDiagnostic(importer.path, spec.line, err.Error())
	}
	return nil
}

func foreignEvidenceCheck(importer specFile, spec specImport, root, target, profile string, source []byte) attestation.EvidenceCheck {
	effective := importer.caps
	if spec.allow != nil {
		effective &= capabilities(spec.allow)
	}
	var allowedCaps []string
	if effective != 0 {
		allowedCaps = effective.names()
	}
	overflow := string(importer.overflow)
	if overflow == "" {
		overflow = string(checkedOverflow)
	}
	return attestation.EvidenceCheck{
		Core:        coreVersionID,
		Profile:     profile,
		SpecKeys:    attestationKeys(root, target),
		SpecBytes:   source,
		Overflow:    overflow,
		AllowedCaps: allowedCaps,
		ReadInput:   confinedInputReader(root, filepath.Dir(target)),
	}
}

func confinedInputReader(root, specDir string) func(string) ([]byte, error) {
	return func(rel string) ([]byte, error) {
		if !syntax.SafePath(rel, true) {
			return nil, fmt.Errorf("unsafe checked_input path %q", rel)
		}
		norm := filepath.FromSlash(strings.ReplaceAll(rel, "\\", "/"))
		candidate := filepath.Join(root, norm)
		if data, err := readConfinedFile(root, candidate); err == nil {
			return data, nil
		}
		if specDir != root {
			alt := filepath.Join(specDir, norm)
			if data, err := readConfinedFile(root, alt); err == nil {
				return data, nil
			}
		}
		return nil, fmt.Errorf("checked_input %q not found in workspace", rel)
	}
}

func (w *dependencyWorkspace) resolveForeignChildren(file specFile, root, target string) *Diagnostic {
	for _, child := range file.spec.dependencies.imports {
		path, err := confinedImport(root, target, child.path)
		if err != nil {
			return dependencyDiagnostic(target, child.line, err.Error())
		}
		if specfile.IsLeaf(filepath.Base(path)) {
			if d := w.resolveImport(file, child); d != nil {
				return d
			}
		} else if d := w.resolveForeign(file, child, root, path); d != nil {
			return d
		}
	}
	return nil
}

func foreignBoundary(model *syntax.DocumentAST) error {
	if model.Kind != "behavior" {
		return fmt.Errorf("foreign import %s must provide a concrete Behavior boundary", model.Name)
	}
	if len(model.ExpectFailure) != 0 {
		return fmt.Errorf("foreign import %s cannot declare ## Expect Failure", model.Name)
	}
	for _, fn := range model.Functions {
		if !portableBoundaryType(fn.Return) {
			return fmt.Errorf("foreign function %s::%s has an unsupported return mapping %s", model.Name, fn.Name, fn.Return)
		}
		for _, param := range fn.Parameters {
			if !portableBoundaryType(param.Type) || param.Type == "unit" {
				return fmt.Errorf("foreign function %s::%s has an unsupported parameter mapping %s", model.Name, fn.Name, param.Type)
			}
		}
	}
	return nil
}

func portableBoundaryType(name string) bool {
	return slices.Contains([]string{"bool", "i32", "i64", "int", "f64", "bytes", "string", "unit"}, name)
}

func foreignPermissions(root, target string, leaf PermissionAST) (capabilitySet, error) {
	dirs := []string{}
	for dir := filepath.Dir(target); isWithin(root, dir); dir = filepath.Dir(dir) {
		dirs = append(dirs, dir)
		if dir == root {
			break
		}
	}
	slices.Reverse(dirs)
	extension := filepath.Ext(target[:len(target)-len(".v.md")]) + ".v.md"
	var ceiling manifestCeiling
	for _, dir := range dirs {
		policy, err := foreignManifest(root, dir, extension)
		if err != nil {
			return 0, err
		}
		ceiling, err = ceiling.narrowPermissions(goPolicy{permissions: policy})
		if err != nil {
			return 0, err
		}
	}
	ceiling, err := ceiling.narrowPermissions(goPolicy{permissions: leaf})
	return ceiling.caps, err
}

func foreignManifest(root, dir, extension string) (PermissionAST, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "_*"+extension))
	if err != nil {
		return PermissionAST{}, err
	}
	switch len(paths) {
	case 0:
		return emptyPermissions(), nil
	case 1:
		data, err := readConfinedFile(root, paths[0])
		if err != nil {
			return PermissionAST{}, err
		}
		model, err := syntax.Parse(bytes.NewReader(data))
		if err != nil {
			return PermissionAST{}, fmt.Errorf("%s: %w", display(paths[0]), err)
		}
		return PermissionAST(model.Permissions), nil
	default:
		return PermissionAST{}, fmt.Errorf("multiple inherited foreign manifests in %s", display(dir))
	}
}

func foreignProfile(path string) string {
	switch {
	case strings.HasSuffix(path, ".wasm.v.md"), strings.HasSuffix(path, ".trn.v.md"):
		return "verifiedmark-wasm/0.3"
	case strings.HasSuffix(path, ".rs.v.md"):
		return "verifiedmark-rust/0.3"
	case strings.HasSuffix(path, ".cs.v.md"):
		return "verifiedmark-dotnet/0.3"
	case strings.HasSuffix(path, ".py.v.md"):
		return "verifiedmark-python/0.2"
	case strings.HasSuffix(path, ".ts.v.md"), strings.HasSuffix(path, ".js.v.md"):
		return "verifiedmark-ts/0.2"
	default:
		return ""
	}
}

func attestationKeys(root, path string) []string {
	var keys []string
	add := func(k string) {
		if k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if relative, err := filepath.Rel(root, path); err == nil {
		add(filepath.ToSlash(relative))
	}
	if key := digestKey(path); key != "" {
		add(key)
	}
	add(filepath.Base(path))
	return keys
}

func verifyAttestation(root, path string, check attestation.EvidenceCheck, bundleData []byte) error {
	if len(bundleData) != 0 {
		bundle, err := attestation.ParseBundle(bundleData)
		if err != nil {
			return fmt.Errorf("attestation bundle for %s: %w", display(path), err)
		}
		matched, err := bundle.CheckEvidence(check)
		if err != nil {
			return fmt.Errorf("attestation bundle for %s: %w", display(path), err)
		}
		if matched {
			return nil
		}
	}
	data, err := readConfinedFile(root, path+".verified.json")
	if err != nil {
		return fmt.Errorf("attestation for %s: %w", display(path), err)
	}
	if err := attestation.VerifyEvidence(data, check); err != nil {
		return fmt.Errorf("attestation for %s: %w", display(path), err)
	}
	return nil
}
