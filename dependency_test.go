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
	writeDependencySpec(t, dir, "pricing.rs.v.md", foreign)
	options := storeypole.VerifyOptions{}
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "dependencies")
	sidecar := fmt.Sprintf(`{"schema_version":"verifiedmark-report/0.2","profile":"verifiedmark-rust/0.2","passed":true,"diagnostics":[],"digests":{"pricing.rs.v.md":"sha256:%x"}}`, sha256.Sum256([]byte(foreign)))
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", sidecar)
	if report := storeypole.Verify(t.Context(), []string{dir}, options); !report.Passed {
		t.Fatalf("valid attestation failed: %+v", report)
	}
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", strings.Replace(sidecar, "\"passed\":true", "\"passed\":true,\"extensions\":{\"partial_conformance\":true}", 1))
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, options), "dependencies")
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", sidecar)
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
