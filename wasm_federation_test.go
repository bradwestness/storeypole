package storeypole_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
	"github.com/zeebo/blake3"
)

func writeDependencyBytes(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func testWasmSection(id byte, payload []byte) []byte {
	out := []byte{id, byte(len(payload))}
	return append(out, payload...)
}

func testWasmFunc(name string, params, results, body []byte) []byte {
	out := []byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00}
	tp := append([]byte{0x01, 0x60, byte(len(params))}, params...)
	tp = append(tp, byte(len(results)))
	tp = append(tp, results...)
	out = append(out, testWasmSection(1, tp)...)
	out = append(out, testWasmSection(3, []byte{0x01, 0x00})...)
	exp := append([]byte{0x01, byte(len(name))}, []byte(name)...)
	exp = append(exp, 0x00, 0x00)
	out = append(out, testWasmSection(7, exp)...)
	fn := append([]byte{0x00}, body...)
	fn = append(fn, 0x0b)
	code := append([]byte{0x01, byte(len(fn))}, fn...)
	return append(out, testWasmSection(10, code)...)
}

func wasmIdentityI64(name string) []byte {
	return testWasmFunc(name, []byte{0x7e}, []byte{0x7e}, []byte{0x20, 0x00})
}

func wasmIncI64(name string) []byte {
	return testWasmFunc(name, []byte{0x7e}, []byte{0x7e}, []byte{0x20, 0x00, 0x42, 0x01, 0x7c})
}

func wasmWithinLimitBool(name string) []byte {
	return testWasmFunc(name, []byte{0x7e}, []byte{0x7f}, []byte{0x20, 0x00, 0x42, 0x07, 0x57})
}

func TestWasmFederationProvesAndExecutesImportedArtifact(t *testing.T) {
	requireZ3(t)
	foreignSpec := "# native\n## Permissions\n- Only: `pure`\n## Limits\n- Overflow: checked\n## Behavior\n" +
		"### `inc(value: i64) -> i64`\n- Given `value < 9223372036854775807`\n- Returns `result == value + 1`\n"
	consumerSpec := "# receiver\n## Permissions\n- Only: `pure`\n## Imports\n- `native.wasm.v.md`\n## Behavior\n" +
		"### `Next(value: i64) -> i64`\n- Given `value < 9223372036854775807`\n- Returns `result == value + 1`\n\n" +
		"| value | returns |\n| --- | --- |\n| 9007199254740993 | 9007199254740994 |\n"
	consumerCode := "//storeypole:wasm native inc\nfunc nativeInc(value int64) int64 { panic(\"wasm\") }\n" +
		"func Next(value int64) int64 { return nativeInc(value) }\n"

	dir := samplePackage(t, consumerSpec, consumerCode)
	writeDependencySpec(t, dir, "native.wasm.v.md", foreignSpec)
	const foreignSrc = "(module native (fn inc (params (val value i64)) (eff) (ret i64) (body (ret (add value 1)))))\n"
	writeDependencySpec(t, dir, "native.trn", foreignSrc)
	incBytes := wasmIncI64("inc")
	writeDependencyBytes(t, dir, "native.wasm", incBytes)

	// Orchestrator array receipt bundle with Core 0.3 evidence[], SHA-256 spec/input digests + BLAKE3 artifact digest.
	specHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreignSpec)))
	srcHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreignSrc)))
	artHash := fmt.Sprintf("blake3:%x", blake3.Sum256(incBytes))
	receipts := fmt.Sprintf(
		`[{"spec":"native.wasm.v.md","report":{"schema_version":"verifiedmark-report/0.3","profile":"verifiedmark-wasm/0.3","passed":true,"stage":"ok","diagnostics":[],"digests":{"native.wasm.v.md":%q},"evidence":[{"spec":"native.wasm.v.md","spec_digest":%q,"core":"verifiedmark-core/0.3","profile":"verifiedmark-wasm/0.3","effective_policy":{"permissions":{"mode":"only","capabilities":["pure"]},"overflow":"checked"},"checked_inputs":{"native.trn":%q},"artifact":{"path":"native.wasm","digest":%q,"abi":"wasm-core-v1"},"eligible":true}]}}]`,
		specHash, specHash, srcHash, artHash,
	)
	receiptPath := filepath.Join(dir, "receipts.json")
	writeDependencySpec(t, dir, "receipts.json", receipts)

	report := storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{Attestations: receiptPath})
	if !report.Passed || report.Summary.Proofs < 1 || report.Summary.Examples != 1 {
		t.Fatalf("expected Wasm federation proof and execution to pass: %+v", report)
	}

	// Missing receipt fails closed at dependencies.
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}), "dependencies")

	// Ineligible evidence fails closed at dependencies.
	writeDependencySpec(t, dir, "receipts.json", strings.Replace(receipts, `"eligible":true`, `"eligible":false`, 1))
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{Attestations: receiptPath}), "dependencies")

	// Unsupported artifact.abi fails closed at dependencies.
	writeDependencySpec(t, dir, "receipts.json", strings.Replace(receipts, `"abi":"wasm-core-v1"`, `"abi":"c-ffi-v1"`, 1))
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{Attestations: receiptPath}), "dependencies")
	writeDependencySpec(t, dir, "receipts.json", receipts)

	// Stale foreign spec fails closed at dependencies.
	writeDependencySpec(t, dir, "native.wasm.v.md", foreignSpec+"\n")
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{Attestations: receiptPath}), "dependencies")
	writeDependencySpec(t, dir, "native.wasm.v.md", foreignSpec)

	// Artifact substitution (valid same-ABI Wasm with different behavior, unchanged receipt) fails at dependencies.
	writeDependencyBytes(t, dir, "native.wasm", wasmIdentityI64("inc"))
	d := rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{Attestations: receiptPath}), "dependencies")
	if !strings.Contains(d.Message, "artifact digest") {
		t.Fatalf("expected artifact digest mismatch diagnostic: %+v", d)
	}

	// Missing .wasm artifact fails closed at dependencies.
	if err := os.Remove(filepath.Join(dir, "native.wasm")); err != nil {
		t.Fatal(err)
	}
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{Attestations: receiptPath}), "dependencies")
}

func TestWasmFederationBoolAndPreconditionProofObligation(t *testing.T) {
	requireZ3(t)
	foreignSpec := "# guard\n## Permissions\n- Only: `pure`\n## Behavior\n" +
		"### `within_limit(value: i64) -> bool`\n- Given `value >= 0`\n- Returns `result == (value <= 7)`\n"
	consumerSpec := "# consumer\n## Permissions\n- Only: `pure`\n## Imports\n- `guard.trn.v.md`\n## Behavior\n" +
		"### `Allowed(value: i64) -> bool`\n- Given `value >= 0`\n- Returns `result == (value <= 7)`\n\n" +
		"| value | returns |\n| --- | --- |\n| 7 | true |\n| 8 | false |\n"
	consumerCode := "//storeypole:wasm guard::within_limit\nfunc wasmLimit(value int64) bool { panic(\"wasm\") }\n" +
		"func Allowed(value int64) bool { return wasmLimit(value) }\n"

	dir := samplePackage(t, consumerSpec, consumerCode)
	writeDependencySpec(t, dir, "guard.trn.v.md", foreignSpec)
	const guardSrc = "(module guard (fn within_limit (params (val value i64)) (eff) (ret bool) (body (ret (le value 7)))))\n"
	writeDependencySpec(t, dir, "guard.trn", guardSrc)
	wasmBytes := wasmWithinLimitBool("within_limit")
	writeDependencyBytes(t, dir, "guard.wasm", wasmBytes)
	specHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreignSpec)))
	srcHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(guardSrc)))
	artHash := fmt.Sprintf("sha256:%x", sha256.Sum256(wasmBytes))
	sidecar := fmt.Sprintf(
		`{"schema_version":"verifiedmark-report/0.3","profile":"verifiedmark-wasm/0.3","passed":true,"stage":"ok","diagnostics":[],"digests":{"guard.trn.v.md":%q},"evidence":[{"spec":"guard.trn.v.md","spec_digest":%q,"core":"verifiedmark-core/0.3","profile":"verifiedmark-wasm/0.3","effective_policy":{"permissions":{"mode":"only","capabilities":["pure"]},"overflow":"checked"},"checked_inputs":{"guard.trn":%q},"artifact":{"path":"guard.wasm","digest":%q,"abi":"wasm-core-v1"},"eligible":true}]}`,
		specHash, specHash, srcHash, artHash,
	)
	writeDependencySpec(t, dir, "guard.trn.v.md.verified.json", sidecar)

	if report := storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}); !report.Passed || report.Summary.Examples != 2 {
		t.Fatalf("expected bool Wasm import to verify and execute: %+v", report)
	}

	// Dropping the caller's precondition must fail at proof stage.
	weakened := strings.Replace(consumerSpec, "- Given `value >= 0`\n", "", 1)
	writeDependencySpec(t, dir, "sample.go.v.md", weakened)
	d := rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}), "proof")
	if !strings.Contains(d.Message, "preconditions") {
		t.Fatalf("expected Wasm precondition obligation failure: %+v", d)
	}

	// Receipt missing evidence[].artifact fails closed at dependencies.
	writeDependencySpec(t, dir, "sample.go.v.md", consumerSpec)
	noArtifactDigest := fmt.Sprintf(
		`{"schema_version":"verifiedmark-report/0.3","profile":"verifiedmark-wasm/0.3","passed":true,"stage":"ok","diagnostics":[],"digests":{"guard.trn.v.md":%q},"evidence":[{"spec":"guard.trn.v.md","spec_digest":%q,"core":"verifiedmark-core/0.3","profile":"verifiedmark-wasm/0.3","effective_policy":{"permissions":{"mode":"only","capabilities":["pure"]},"overflow":"checked"},"checked_inputs":{"guard.trn":%q},"eligible":true}]}`,
		specHash, specHash, srcHash,
	)
	writeDependencySpec(t, dir, "guard.trn.v.md.verified.json", noArtifactDigest)
	d = rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}), "dependencies")
	if !strings.Contains(d.Message, "artifact digest") {
		t.Fatalf("expected missing artifact digest diagnostic: %+v", d)
	}
}
