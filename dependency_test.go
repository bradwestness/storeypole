package storeypole_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

const gateway = "# payments/gateway\n## Interface\n### `Charge(cents: i64) -> bool`\n" +
	"- Given `cents > 0`\n- Returns `result`\n"

const gatewayImpl = "# payments/service\n## Implements\n- `payments/gateway`\n## Behavior\n" +
	"### `Charge(amount: i64) -> bool`\n- Returns `result == (amount > 0)`\n"

func TestInterfaceRefinementOverlaysContracts(t *testing.T) {
	requireZ3(t)
	dir := samplePackage(t, gatewayImpl, "func Charge(amount int64) bool { return amount > 0 }")
	writeDependencySpec(t, dir, "interfaces/gateway.go.v.md", gateway)
	options := storeypole.VerifyOptions{}
	if report := storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, options); !report.Passed {
		t.Fatalf("exact interface and positional argument refinement failed: %+v", report)
	}
	writeDependencySpec(t, dir, "interfaces/gateway.go.v.md", strings.Replace(gateway, "Returns `result`", "Returns `not result`", 1))
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "proof")
	if !strings.Contains(d.Message, "payments/gateway") {
		t.Fatalf("missing interface context in %+v", d)
	}
}

func TestInterfaceRefinementRejectsStrongerPreconditions(t *testing.T) {
	requireZ3(t)
	spec := strings.Replace(gatewayImpl, "- Returns", "- Given `amount >= 2`\n- Returns", 1)
	dir := samplePackage(t, spec, "func Charge(amount int64) bool { return amount > 0 }")
	writeDependencySpec(t, dir, "interfaces/gateway.go.v.md", gateway)
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), "proof")
	if d.Witness == nil || d.Witness.Inputs["cents"] != int64(1) || !strings.Contains(d.Message, "precondition") {
		t.Fatalf("expected stronger-precondition witness: %+v", d)
	}
}

func TestInterfaceMustHaveNoGoArtifact(t *testing.T) {
	dir := samplePackage(t, gateway, "func Charge(cents int64) bool { return true }")
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), "check")
	if !strings.Contains(d.Message, "interface") || !strings.Contains(d.File, "sample.go") {
		t.Fatalf("expected spec-only artifact diagnostic: %+v", d)
	}
}

func TestBindingResolvesAndProvesDefaultImplementation(t *testing.T) {
	requireZ3(t)
	spec := strings.Replace(gatewayImpl, "## Implements\n- `payments/gateway`\n", "", 1)
	dir := samplePackage(t, spec, "func Charge(amount int64) bool { return amount > 0 }")
	writeDependencySpec(t, dir, "interfaces/gateway.go.v.md", gateway)
	writeDependencySpec(t, dir, "_policy.go.v.md", "# composition\n## Bindings\n- `payments/gateway` = `payments/service`\n")
	report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{})
	if !report.Passed {
		t.Fatalf("binding failed: %+v", report)
	}
	writeDependencySpec(t, dir, "_policy.go.v.md", "# composition\n## Bindings\n- `payments/gateway` = `payments/unknown`\n")
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), "dependencies")
}

func writeDependencySpec(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGoImportsVerifyLinkedCalleeAndTopology(t *testing.T) {
	requireZ3(t)
	spec := "# consumer\n## Imports\n- `provider` from `provider/provider.go.v.md`\n## Behavior\n" +
		"### `Value(x: i64) -> i64`\n- Given `x >= 0`\n- Returns `result == x`\n" +
		"#### Scenario: linked call\n- When `Value(8)`\n- Then `returns == 8`\n" +
		"## Topology\n~~~mermaid\nflowchart LR\nconsumer -->|pure| provider\n~~~\n"
	code := "import \"example.com/sample/provider\"; func Value(x int64) int64 { return provider.Pass(x) }"
	dir := samplePackage(t, spec, code)
	writeDependencySpec(t, dir, "provider/provider.go", "package provider\nfunc Pass(x int64) int64 { return x }\n")
	implementation := "# provider\n## Behavior\n### `Pass(x: i64) -> i64`\n- Given `x >= 0`\n- Returns `result == x`\n"
	writeDependencySpec(t, dir, "provider/provider.go.v.md", implementation)
	options := storeypole.VerifyOptions{}
	if report := storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, options); !report.Passed {
		t.Fatalf("linked import failed: %+v", report)
	}
	writeDependencySpec(t, dir, "provider/provider.go.v.md", strings.Replace(implementation, "Given `x >= 0`", "Given `x > 0`", 1))
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "proof")
	if !strings.Contains(d.Message, "preconditions") {
		t.Fatalf("expected linked callee precondition obligation: %+v", d)
	}
	writeDependencySpec(t, dir, "sample.go.v.md", strings.Replace(spec, "|pure|", "|alloc|", 1))
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "dependencies")
}

func TestGoImportCycleFailsBeforeTypeChecking(t *testing.T) {
	consumer := strings.Replace(identitySpec, "## Behavior", "## Imports\n- `cycle/peer.go.v.md`\n## Behavior", 1)
	dir := samplePackage(t, consumer, "func Value(x int64) int64 { return x }")
	peer := strings.Replace(identitySpec, "## Behavior", "## Imports\n- `../sample.go.v.md`\n## Behavior", 1)
	writeDependencySpec(t, dir, "cycle/peer.go.v.md", peer)
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), "dependencies")
	if !strings.Contains(d.Message, "cyclic") {
		t.Fatalf("expected import cycle, got %+v", d)
	}
}

func TestForeignImportRequiresMatchingPassingAttestation(t *testing.T) {
	requireZ3(t)
	consumer := strings.Replace(identitySpec, "## Behavior", "## Imports\n- `pricing.rs.v.md`\n## Behavior", 1)
	dir := samplePackage(t, consumer, "func Value(x int64) int64 { return x }")
	const foreign = "# pricing\n## Permissions\n- Only: `pure`\n## Behavior\n### `price() -> i64`\n- Returns `result == 1`\n"
	const foreignSrc = "pub fn price() -> i64 { 1 }\n"
	writeDependencySpec(t, dir, "pricing.rs.v.md", foreign)
	writeDependencySpec(t, dir, "pricing.rs", foreignSrc)
	options := storeypole.VerifyOptions{}
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "dependencies")
	sidecar := fmt.Sprintf(
		`{"schema_version":"verifiedmark-report/0.3","profile":"verifiedmark-rust/0.3","passed":true,"stage":"ok","diagnostics":[],"digests":{"pricing.rs.v.md":"sha256:%x"},"evidence":[{"spec":"pricing.rs.v.md","spec_digest":"sha256:%x","core":"verifiedmark-core/0.3","profile":"verifiedmark-rust/0.3","effective_policy":{"permissions":{"mode":"only","capabilities":["pure"]},"overflow":"checked"},"checked_inputs":{"pricing.rs":"sha256:%x"},"eligible":true}]}`,
		sha256.Sum256([]byte(foreign)), sha256.Sum256([]byte(foreign)), sha256.Sum256([]byte(foreignSrc)),
	)
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", sidecar)
	if report := storeypole.Verify(t.Context(), []string{dir}, options); !report.Passed {
		t.Fatalf("valid attestation failed: %+v", report)
	}
	// Ineligible evidence must fail closed at dependencies.
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", strings.Replace(sidecar, `"eligible":true`, `"eligible":false`, 1))
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "dependencies")
	// Incompatible overflow policy must fail closed at dependencies.
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", strings.Replace(sidecar, `"overflow":"checked"`, `"overflow":"unbounded"`, 1))
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "dependencies")
	// Stale checked_input must fail closed at dependencies.
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", sidecar)
	writeDependencySpec(t, dir, "pricing.rs", foreignSrc+"\n")
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "dependencies")
	writeDependencySpec(t, dir, "pricing.rs", foreignSrc)
	// Stale foreign spec must fail closed at dependencies.
	writeDependencySpec(t, dir, "pricing.rs.v.md", foreign+"\n")
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "dependencies")
}

func TestInterfaceRefinementCannotAssumeStrongerRecordInvariant(t *testing.T) {
	requireZ3(t)
	spec := "# service\n## Implements\n- `model/identity`\n## Invariants\n- `Counter`: `Value >= 0`\n" +
		"## Behavior\n### `Copy(c: Counter) -> Counter`\n- Returns `result == c`\n"
	iface := "# model/identity\n## Invariants\n- `Counter`: `Value >= -1`\n" +
		"## Interface\n### `Copy(input: Counter) -> Counter`\n- Returns `result == input`\n"
	dir := samplePackage(t, spec, "type Counter struct { Value int64 }; func Copy(c Counter) Counter { return c }")
	writeDependencySpec(t, dir, "model/model.go.v.md", iface)
	d := rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), "proof")
	if d.Witness == nil {
		t.Fatal("missing interface proof witness")
	}
	witness, _ := d.Witness.Inputs["input"].(map[string]any)
	if witness["Value"] != int64(-1) {
		t.Fatalf("expected counterexample in the interface-only input domain: %+v", d.Witness)
	}
}

func TestNamedImplementationsRefineTheSameInterface(t *testing.T) {
	requireZ3(t)
	spec := "# payments/methods\n## Implements\n- `Fixed` : `payments/gateway`\n- `Percent` : `payments/gateway`\n" +
		"## Behavior\n### `Fixed::Charge(self: Fixed, amount: i64) -> bool`\n- Returns `result == (amount > 0)`\n" +
		"### `Percent::Charge(self: Percent, amount: i64) -> bool`\n- Returns `result == (amount > 0)`\n"
	code := `type Fixed struct { Policy int64 }
type Percent struct { Policy int64 }
func (Fixed) Charge(amount int64) bool { return amount > 0 }
func (Percent) Charge(amount int64) bool { return amount > 0 }
`
	dir := samplePackage(t, spec, code)
	writeDependencySpec(t, dir, "interfaces/gateway.go.v.md", gateway)
	options := storeypole.VerifyOptions{}
	if report := storeypole.Verify(t.Context(), []string{dir}, options); !report.Passed {
		t.Fatalf("named interface refinements failed: %+v", report)
	}
	writeDependencySpec(t, dir, "_policy.go.v.md", "# bindings\n## Bindings\n- `payments/gateway` = `payments/methods::Fixed`\n")
	if report := storeypole.Verify(t.Context(), []string{dir}, options); !report.Passed {
		t.Fatalf("named interface binding failed: %+v", report)
	}
}

func TestForeignImportProfilesAndAttestationBundle(t *testing.T) {
	requireZ3(t)
	cases := []struct {
		file    string
		srcFile string
		profile string
	}{
		{"calc.py.v.md", "calc.py", "verifiedmark-python/0.2"},
		{"calc.ts.v.md", "calc.ts", "verifiedmark-ts/0.2"},
		{"calc.trn.v.md", "calc.trn", "verifiedmark-wasm/0.3"},
	}
	const foreign = "# calc\n## Permissions\n- Only: `pure`\n## Behavior\n### `step(x: i64) -> i64`\n- Returns `result == x`\n"
	const foreignSrc = "step(x) = x\n"
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			consumer := strings.Replace(identitySpec, "## Behavior", "## Imports\n- `"+tc.file+"`\n## Behavior", 1)
			dir := samplePackage(t, consumer, "func Value(x int64) int64 { return x }")
			writeDependencySpec(t, dir, tc.file, foreign)
			writeDependencySpec(t, dir, tc.srcFile, foreignSrc)
			artifact := ""
			if tc.profile == "verifiedmark-wasm/0.3" {
				wasmBytes := wasmIdentityI64("step")
				writeDependencyBytes(t, dir, "calc.wasm", wasmBytes)
				artifact = fmt.Sprintf(`,"artifact":{"path":"calc.wasm","digest":"sha256:%x","abi":"wasm-core-v1"}`, sha256.Sum256(wasmBytes))
			}
			specDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreign)))
			srcDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreignSrc)))
			bundle := fmt.Sprintf(
				`{"schema_version":"verifiedmark-report/0.3","passed":true,"stage":"ok","diagnostics":[],"reports":[{"schema_version":"verifiedmark-report/0.3","profile":%q,"passed":true,"stage":"ok","diagnostics":[],"digests":{%q:%q},"evidence":[{"spec":%q,"spec_digest":%q,"core":"verifiedmark-core/0.3","profile":%q,"effective_policy":{"permissions":{"mode":"only","capabilities":["pure"]},"overflow":"checked"},"checked_inputs":{%q:%q}%s,"eligible":true}]}]}`,
				tc.profile, tc.file, specDigest, tc.file, specDigest, tc.profile, tc.srcFile, srcDigest, artifact,
			)
			bundlePath := filepath.Join(dir, "bundle.json")
			writeDependencySpec(t, dir, "bundle.json", bundle)
			if report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{Attestations: bundlePath}); !report.Passed {
				t.Fatalf("foreign import %s with bundle failed: %+v", tc.file, report)
			}
			tampered := strings.Replace(bundle, fmt.Sprintf("%x", sha256.Sum256([]byte(foreign))), strings.Repeat("0", 64), 2)
			writeDependencySpec(t, dir, "bundle.json", tampered)
			rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{Attestations: bundlePath}), "dependencies")
		})
	}
}

func TestCrossPackageMethodLinkingAndInterfaceBinding(t *testing.T) {
	requireZ3(t)
	methodsSpec := "# payments/methods\n## Implements\n- `Fixed` : `payments/gateway`\n- `Percent` : `payments/gateway`\n" +
		"## Invariants\n- `Account`: `Balance >= 0`\n## Behavior\n" +
		"### `Fixed::Charge(self: Fixed, amount: i64) -> bool`\n- Returns `result == (amount > 0)`\n" +
		"### `Percent::Charge(self: Percent, amount: i64) -> bool`\n- Returns `result == (amount > 0)`\n" +
		"### `Account::Deposit(a: mut Account, amount: i64) -> unit`\n- Given `amount >= 0`\n- Given `a.Balance <= 1000 - amount`\n" +
		"- Returns `a.Balance == old(a.Balance) + amount`\n"
	methodsCode := `package methods
type Fixed struct { Policy int64 }
type Percent struct { Policy int64 }
type Account struct { Balance int64 }
func (Fixed) Charge(amount int64) bool { return amount > 0 }
func (Percent) Charge(amount int64) bool { return amount > 0 }
func (a *Account) Deposit(amount int64) { a.Balance += amount }
`
	consumerSpec := "# consumer\n## Imports\n- `interfaces/gateway.go.v.md`\n## Behavior\n" +
		"### `Pay(amount: i64) -> bool`\n- Returns `result == (amount > 0)`\n" +
		"#### Scenario: charge via bound method\n- When `Pay(5)`\n- Then `returns == true`\n- When `Pay(0)`\n- Then `returns == false`\n"
	consumerCode := `import "example.com/sample/methods"
func Pay(amount int64) bool {
	if amount <= 0 {
		return false
	}
	f := methods.Fixed{Policy: 1}
	return f.Charge(amount)
}`
	dir := samplePackage(t, consumerSpec, consumerCode)
	writeDependencySpec(t, dir, "interfaces/gateway.go.v.md", gateway)
	writeDependencySpec(t, dir, "methods/methods.go", methodsCode)
	writeDependencySpec(t, dir, "methods/methods.go.v.md", methodsSpec)
	writeDependencySpec(t, dir, "_policy.go.v.md", "# bindings\n## Bindings\n- `payments/gateway` = `payments/methods::Fixed`\n")

	if report := storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}); !report.Passed {
		t.Fatalf("cross-package bound method call failed: %+v", report)
	}

	// Calling the unbound Percent::Charge through the Fixed binding must fail closed at capabilities.
	wrongCode := strings.Replace(consumerCode, "methods.Fixed{Policy: 1}", "methods.Percent{Policy: 1}", 1)
	writeDependencySpec(t, dir, "sample.go", "package sample\n"+wrongCode+"\n")
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}), "capabilities")

	// Direct import allows mutable pointer receiver method calls across packages.
	mutSpec := "# mutconsumer\n## Imports\n- `methods/methods.go.v.md`\n## Behavior\n" +
		"### `Fund(amount: i64) -> i64`\n- Given `0 <= amount <= 100`\n- Returns `result == amount`\n" +
		"#### Scenario: deposit via imported mut method\n- When `Fund(25)`\n- Then `returns == 25`\n"
	mutCode := "package sample\nimport \"example.com/sample/methods\"\nfunc Fund(amount int64) int64 {\n\tvar a methods.Account\n\ta.Deposit(amount)\n\treturn a.Balance\n}\n"
	writeDependencySpec(t, dir, "sample.go.v.md", mutSpec)
	writeDependencySpec(t, dir, "sample.go", mutCode)
	if report := storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}); !report.Passed {
		t.Fatalf("cross-package mutable method call failed: %+v", report)
	}
}
