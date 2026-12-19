package storeypole

import (
	"fmt"
	"go/ast"
	"go/types"
	"math/big"
	"path/filepath"
	"strings"

	"github.com/bradwestness/storeypole/internal/attestation"
	"github.com/bradwestness/storeypole/internal/syntax"
	"github.com/bradwestness/storeypole/internal/wasmexec"
	"golang.org/x/tools/go/ssa"
)

type wasmModuleBinding struct {
	specPath string
	name     string
	module   *wasmexec.Module
	entries  map[string]entry
}

type wasmCallTarget struct {
	entry  entry
	module *wasmexec.Module
	export string
}

func wasmArtifactPath(specPath string) string {
	switch {
	case strings.HasSuffix(specPath, ".wasm.v.md"):
		return strings.TrimSuffix(specPath, ".wasm.v.md") + ".wasm"
	case strings.HasSuffix(specPath, ".trn.v.md"):
		return strings.TrimSuffix(specPath, ".trn.v.md") + ".wasm"
	default:
		return ""
	}
}

func verifyAttestationWithArtifact(root, path, profile string, source []byte, artifactPath string, artifact, bundleData []byte) error {
	keys := attestationKeys(root, path)
	var artifactKeys []string
	if artifactPath != "" {
		artifactKeys = attestationKeys(root, artifactPath)
	}
	if len(bundleData) != 0 {
		bundle, err := attestation.ParseBundle(bundleData)
		if err != nil {
			return fmt.Errorf("attestation bundle for %s: %w", display(path), err)
		}
		matched, err := bundle.CheckArtifact(profile, keys, source, artifactKeys, artifact)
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
	if err := attestation.VerifyArtifact(data, profile, keys, source, artifactKeys, artifact); err != nil {
		return fmt.Errorf("attestation for %s: %w", display(path), err)
	}
	return nil
}

func resolveWasmModule(root, target, profile string, source []byte, model *syntax.DocumentAST, caps capabilitySet, bundleData []byte) (*wasmModuleBinding, error) {
	artifactPath := wasmArtifactPath(target)
	wasmBytes, err := readConfinedFile(root, artifactPath)
	if err != nil {
		return nil, fmt.Errorf("wasm artifact %s: %w", display(artifactPath), err)
	}
	if err := verifyAttestationWithArtifact(root, target, profile, source, artifactPath, wasmBytes, bundleData); err != nil {
		return nil, err
	}
	mod, err := wasmexec.Decode(wasmBytes)
	if err != nil {
		return nil, fmt.Errorf("decode wasm artifact %s: %w", display(artifactPath), err)
	}
	mode := foreignOverflowMode(model, source)
	entries, err := buildWasmEntries(target, model, mod, caps, mode)
	if err != nil {
		return nil, err
	}
	return &wasmModuleBinding{specPath: target, name: model.Name, module: mod, entries: entries}, nil
}

func foreignOverflowMode(model *syntax.DocumentAST, source []byte) overflowMode {
	switch model.Limits.Overflow {
	case "checked":
		return checkedOverflow
	case "bv":
		return bitVectorOverflow
	case "unbounded":
		if strings.Contains(string(source), "unbounded") {
			return unboundedOverflow
		}
		return checkedOverflow
	default:
		return checkedOverflow
	}
}

func buildWasmEntries(specPath string, model *syntax.DocumentAST, mod *wasmexec.Module, caps capabilitySet, mode overflowMode) (map[string]entry, error) {
	constants := foreignConstants(model.Constants)
	entries := make(map[string]entry, len(model.Functions))
	for _, fnAST := range model.Functions {
		fn, err := foreignFunction(fnAST, constants, mode)
		if err != nil {
			return nil, fmt.Errorf("%s::%s: %w", model.Name, fnAST.Name, err)
		}
		if err := validateWasmExportABI(mod, fn); err != nil {
			return nil, fmt.Errorf("%s::%s: %w", model.Name, fnAST.Name, err)
		}
		entries[fn.name] = entry{function: fn, spec: specPath, caps: caps}
	}
	return entries, nil
}

func foreignConstants(items []syntax.ConstantAST) map[string]specConstant {
	out := make(map[string]specConstant, len(items))
	for _, item := range items {
		norm := item.Raw
		if n, ok := syntax.ParseInteger(item.Raw); ok {
			norm = n.String()
		}
		out[item.Name] = specConstant{raw: item.Raw, normalized: norm}
	}
	return out
}

func foreignFunction(fnAST syntax.FunctionAST, constants map[string]specConstant, mode overflowMode) (function, error) {
	fn := function{
		name:      fnAST.Name,
		method:    fnAST.Name,
		line:      fnAST.Line,
		result:    goType(fnAST.Return),
		surface:   fnAST.Return,
		constants: constants,
		overflow:  mode,
	}
	for _, p := range fnAST.Parameters {
		gt := goType(p.Type)
		if gt == "" {
			return function{}, fmt.Errorf("unsupported parameter type %s", p.Type)
		}
		fn.params = append(fn.params, parameter{name: p.Name, goType: gt, surface: p.Type})
	}
	for _, c := range fnAST.Contracts {
		fn.contracts = append(fn.contracts, contract{
			given: c.Kind == "given",
			guard: c.Condition,
			expr:  c.Expr,
			line:  c.Line,
		})
	}
	if err := validateContracts(fn); err != nil {
		return function{}, err
	}
	return fn, nil
}

func validateWasmExportABI(mod *wasmexec.Module, fn function) error {
	sig, ok := mod.Export(fn.name)
	if !ok {
		return fmt.Errorf("missing wasm export %q", fn.name)
	}
	if len(sig.Params) != len(fn.params) {
		return fmt.Errorf("wasm export %q expects %d parameters, spec declares %d", fn.name, len(sig.Params), len(fn.params))
	}
	for i, p := range fn.params {
		want, ok := wasmScalarType(p.goType)
		if !ok || sig.Params[i] != want {
			return fmt.Errorf("wasm export %q parameter %s ABI mismatch", fn.name, p.name)
		}
	}
	if fn.surface == "unit" {
		if len(sig.Results) != 0 {
			return fmt.Errorf("wasm export %q must return unit", fn.name)
		}
		return nil
	}
	want, ok := wasmScalarType(fn.result)
	if !ok || len(sig.Results) != 1 || sig.Results[0] != want {
		return fmt.Errorf("wasm export %q return ABI mismatch", fn.name)
	}
	return nil
}

func wasmScalarType(goTy string) (wasmexec.ValType, bool) {
	switch goTy {
	case "bool", "int32":
		return wasmexec.ValI32, true
	case "int64":
		return wasmexec.ValI64, true
	default:
		return 0, false
	}
}

func (w *dependencyWorkspace) registerWasmImport(importerPath string, spec specImport, binding *wasmModuleBinding) {
	if w.wasmImports[importerPath] == nil {
		w.wasmImports[importerPath] = make(map[string]*wasmModuleBinding)
	}
	w.wasmImports[importerPath][binding.name] = binding
	if spec.alias != "" {
		w.wasmImports[importerPath][spec.alias] = binding
	}
}

func (w *dependencyWorkspace) withWasmLinks(base goLinks, item *goVerification) (goLinks, *Diagnostic) {
	extra, d := w.linkWasmStubs([]*goVerification{item})
	if d != nil {
		return base, d
	}
	if len(extra) == 0 {
		return base, nil
	}
	merged := make(map[*ssa.Function]wasmCallTarget, len(base.wasm)+len(extra))
	for k, v := range base.wasm {
		merged[k] = v
	}
	for k, v := range extra {
		merged[k] = v
	}
	base.wasm = merged
	return base, nil
}

func (w *dependencyWorkspace) linkWasmStubs(items []*goVerification) (map[*ssa.Function]wasmCallTarget, *Diagnostic) {
	linked := make(map[*ssa.Function]wasmCallTarget)
	for _, item := range items {
		if d := w.linkPackageWasmStubs(item, linked); d != nil {
			return nil, d
		}
	}
	return linked, nil
}

func (w *dependencyWorkspace) linkPackageWasmStubs(item *goVerification, linked map[*ssa.Function]wasmCallTarget) *Diagnostic {
	paired := make(map[string]specFile, len(item.files))
	for _, file := range item.files {
		paired[filepath.Clean(strings.TrimSuffix(file.path, ".v.md"))] = file
	}
	for _, file := range item.pkg.Syntax {
		path := filepath.Clean(item.pkg.Fset.PositionFor(file.Pos(), false).Filename)
		spec, ok := paired[path]
		if !ok {
			continue
		}
		for _, decl := range file.Decls {
			fnDecl, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if d := w.bindWasmDecl(item, spec, fnDecl, linked); d != nil {
				return d
			}
		}
	}
	return nil
}

func (w *dependencyWorkspace) bindWasmDecl(item *goVerification, spec specFile, decl *ast.FuncDecl, linked map[*ssa.Function]wasmCallTarget) *Diagnostic {
	modName, exportName, found, err := wasmStubDirective(decl)
	if err != nil {
		pos := item.pkg.Fset.PositionFor(decl.Pos(), false)
		return &Diagnostic{Stage: "check", Spec: display(spec.path), File: display(pos.Filename), Line: pos.Line, Target: decl.Name.Name, Message: err.Error()}
	}
	if !found {
		return nil
	}
	pos := item.pkg.Fset.PositionFor(decl.Pos(), false)
	if decl.Name.IsExported() || decl.Recv != nil {
		return &Diagnostic{Stage: "check", Spec: display(spec.path), File: display(pos.Filename), Line: pos.Line, Target: decl.Name.Name,
			Message: "storeypole:wasm stub must be an unexported package-level function"}
	}
	mod := w.wasmImports[spec.path][modName]
	if mod == nil {
		return &Diagnostic{Stage: "dependencies", Spec: display(spec.path), File: display(pos.Filename), Line: pos.Line, Target: decl.Name.Name,
			Message: fmt.Sprintf("wasm module %q is not imported by %s", modName, spec.spec.name)}
	}
	targetEntry, ok := mod.entries[exportName]
	if !ok {
		return &Diagnostic{Stage: "dependencies", Spec: display(spec.path), File: display(pos.Filename), Line: pos.Line, Target: decl.Name.Name,
			Message: fmt.Sprintf("wasm module %q does not declare %q", modName, exportName)}
	}
	obj, ok := item.pkg.TypesInfo.Defs[decl.Name].(*types.Func)
	if !ok {
		return &Diagnostic{Stage: "check", Spec: display(spec.path), File: display(pos.Filename), Line: pos.Line, Target: decl.Name.Name,
			Message: "cannot resolve wasm stub function"}
	}
	ssaFn := item.ir.Prog.FuncValue(obj)
	if ssaFn == nil {
		return &Diagnostic{Stage: "check", Spec: display(spec.path), File: display(pos.Filename), Line: pos.Line, Target: decl.Name.Name,
			Message: "cannot build SSA for wasm stub function"}
	}
	if err := checkWasmStubSignature(ssaFn.Signature, targetEntry.function); err != nil {
		return &Diagnostic{Stage: "check", Spec: display(spec.path), File: display(pos.Filename), Line: pos.Line, Target: decl.Name.Name, Message: err.Error()}
	}
	linked[ssaFn] = wasmCallTarget{entry: targetEntry, module: mod.module, export: exportName}
	return nil
}

func wasmStubDirective(decl *ast.FuncDecl) (string, string, bool, error) {
	if decl.Doc == nil {
		return "", "", false, nil
	}
	for _, comment := range decl.Doc.List {
		rest, ok := strings.CutPrefix(comment.Text, "//storeypole:wasm")
		if !ok {
			continue
		}
		fields := strings.Fields(strings.TrimSpace(rest))
		if len(fields) == 2 {
			return fields[0], fields[1], true, nil
		}
		if len(fields) == 1 {
			if mod, exp, split := strings.Cut(fields[0], "::"); split && mod != "" && exp != "" {
				return mod, exp, true, nil
			}
			if mod, exp, split := strings.Cut(fields[0], "."); split && mod != "" && exp != "" {
				return mod, exp, true, nil
			}
		}
		return "", "", true, fmt.Errorf("malformed //storeypole:wasm directive; expected '//storeypole:wasm <module> <export>'")
	}
	return "", "", false, nil
}

func checkWasmStubSignature(sig *types.Signature, fn function) error {
	if sig.Variadic() || sig.TypeParams().Len() != 0 || sig.Params().Len() != len(fn.params) {
		return fmt.Errorf("wasm stub signature for %s does not match parameter count", fn.name)
	}
	for i, p := range fn.params {
		if !matches(sig.Params().At(i).Type(), p.goType) {
			return fmt.Errorf("wasm stub parameter %s must have Go type %s", p.name, p.goType)
		}
	}
	results := fn.resultTypes()
	if sig.Results().Len() != len(results) {
		return fmt.Errorf("wasm stub for %s must have %d return value(s)", fn.name, len(results))
	}
	for i, rt := range results {
		if !matches(sig.Results().At(i).Type(), rt) {
			return fmt.Errorf("wasm stub return value %d must have Go type %s", i+1, rt)
		}
	}
	return nil
}

func callWasmConcrete(target wasmCallTarget, args []concreteValue) ([]concreteValue, error) {
	wasmArgs := make([]wasmexec.Value, len(target.entry.params))
	for i, p := range target.entry.params {
		val, err := toWasmValue(p.goType, args[i])
		if err != nil {
			return nil, fmt.Errorf("wasm argument %s: %w", p.name, err)
		}
		wasmArgs[i] = val
	}
	results, err := target.module.Call(target.export, wasmArgs, wasmexec.DefaultMaxSteps)
	if err != nil {
		return nil, fmt.Errorf("execute wasm %s: %w", target.export, err)
	}
	if target.entry.surface == "unit" {
		return nil, nil
	}
	if len(results) != 1 {
		return nil, fmt.Errorf("wasm %s returned %d values, expected 1", target.export, len(results))
	}
	val, err := fromWasmValue(target.entry.result, results[0])
	if err != nil {
		return nil, fmt.Errorf("wasm %s return: %w", target.export, err)
	}
	return []concreteValue{val}, nil
}

func toWasmValue(goTy string, v concreteValue) (wasmexec.Value, error) {
	switch goTy {
	case "bool":
		b, ok := v.data.(bool)
		if !ok {
			return wasmexec.Value{}, fmt.Errorf("expected bool")
		}
		if b {
			return wasmexec.I32(1), nil
		}
		return wasmexec.I32(0), nil
	case "int32":
		n, ok := v.data.(*big.Int)
		if !ok || !fitsSigned(n, 32) {
			return wasmexec.Value{}, fmt.Errorf("expected int32")
		}
		return wasmexec.I32(int32(n.Int64())), nil
	case "int64":
		n, ok := v.data.(*big.Int)
		if !ok || !n.IsInt64() {
			return wasmexec.Value{}, fmt.Errorf("expected int64")
		}
		return wasmexec.I64(n.Int64()), nil
	default:
		return wasmexec.Value{}, fmt.Errorf("unsupported wasm scalar type %s", goTy)
	}
}

func fromWasmValue(goTy string, v wasmexec.Value) (concreteValue, error) {
	switch goTy {
	case "bool":
		if v.Type != wasmexec.ValI32 || (v.I32 != 0 && v.I32 != 1) {
			return concreteValue{}, fmt.Errorf("invalid wasm bool return %d", v.I32)
		}
		return concreteBool(v.I32 == 1), nil
	case "int32":
		if v.Type != wasmexec.ValI32 {
			return concreteValue{}, fmt.Errorf("expected wasm i32 return")
		}
		return concreteInt(int64(v.I32), 32), nil
	case "int64":
		if v.Type != wasmexec.ValI64 {
			return concreteValue{}, fmt.Errorf("expected wasm i64 return")
		}
		return concreteInt(v.I64, 64), nil
	default:
		return concreteValue{}, fmt.Errorf("unsupported wasm scalar return type %s", goTy)
	}
}
