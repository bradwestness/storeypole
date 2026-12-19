package storeypole_test

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestCore03FuzzSingleRunEndpointValidation(t *testing.T) {
	requireZ3(t)
	code := "func Echo(x int64) int64 { return x }\nfunc Len(b []byte) int64 { return int64(len(b)) }\n"

	// Singleton range after constant substitution passes with 1 run.
	singleton := "# fuzz03\n## Constants\n- `LIMIT = 7`\n## Behavior\n" +
		"### `Echo(x: i64) -> i64`\n- Returns `result == x`\n" +
		"#### Fuzz (1 runs, `x`: int(7..=LIMIT))\n- `Echo(x) == 7`\n" +
		"### `Len(b: bytes) -> i64`\n- Returns `result == len(b)`\n" +
		"#### Fuzz (1 runs, `b`: bytes(2..=2))\n- `Len(b) == 2`\n"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, singleton, code)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.FuzzRuns != 2 {
		t.Fatalf("expected 1-run singleton fuzz to pass with 2 total runs: %+v", report)
	}

	// Distinct endpoints on int, bytes, ascii, and buf (including via constants) fail at parse.
	for _, tc := range []struct {
		name string
		gen  string
	}{
		{"int varying", "`x`: int(6..=8)"},
		{"int varying via const", "`x`: int(6..=LIMIT)"},
		{"bytes varying", "`x`: bytes(0..=4)"},
		{"ascii varying", "`x`: ascii(1..=3)"},
		{"buf value varying", "`x`: buf(1..=1, 7..=LIMIT)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := "# fuzz03\n## Constants\n- `LIMIT = 9`\n## Behavior\n" +
				"### `Echo(x: i64) -> i64`\n- Returns `result == x`\n" +
				"#### Fuzz (1 runs, " + tc.gen + ")\n- `Echo(7) == 7`\n"
			rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, spec, "func Echo(x int64) int64 { return x }")}, storeypole.VerifyOptions{}), "parse")
		})
	}
}

func TestCore03ScopedHTTPCountsInScenarios(t *testing.T) {
	requireZ3(t)
	source := `import ("net/http"; "strings")
func Dispatch(url string, times int64) int64 {
	if times >= 1 {
		_, err := http.Post(url, "text/plain", strings.NewReader("a"))
		if err != nil { return -1 }
	}
	if times >= 2 {
		_, err := http.Post(url, "text/plain", strings.NewReader("b"))
		if err != nil { return -2 }
	}
	return times
}
`
	spec := "# httpcounts\n## Permissions\n- Only: `http, alloc`\n## Behavior\n" +
		"### `Dispatch(url: string, times: i64) -> i64`\n" +
		"#### Scenario: cumulative and last call counts including timeouts and clock advance\n" +
		"- Given `http POST \"https://api.example/charge\" -> 200 'ok'`\n" +
		"- Given `http POST \"https://api.example/slow\" -> timeout`\n" +
		"- When `Dispatch(\"https://api.example/charge\", 2)`\n" +
		"- Then `returns == 2`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 2 times`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 2 times in last call`\n" +
		"- When `advance_clock(5s)`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 2 times in last call`\n" +
		"- When `Dispatch(\"https://api.example/charge\", 1)`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 1 times in last call`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 3 times`\n" +
		"- When `Dispatch(\"https://api.example/slow\", 1)`\n" +
		"- Then `returns == -1`\n" +
		"- Then `http POST \"https://api.example/slow\" was called 1 times in last call`\n" +
		"- Then `http POST \"https://api.example/slow\" was called 1 times`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 0 times in last call`\n"

	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	if !report.Passed {
		t.Fatalf("scoped HTTP count scenario failed: %+v", report)
	}

	// Last-call check before any function invocation (only advance_clock) must fail at scenario.
	noCallSpec := "# httpcounts\n## Permissions\n- Only: `http, alloc`\n## Behavior\n" +
		"### `Dispatch(url: string, times: i64) -> i64`\n" +
		"#### Scenario: no call yet\n- When `advance_clock(1s)`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 0 times in last call`\n"
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, noCallSpec, source)}, storeypole.VerifyOptions{}), "scenario")

	// Negative or non-integer counts must be rejected at parse.
	for _, bad := range []string{"-1", "1.5", "two"} {
		badSpec := strings.Replace(spec, "was called 2 times", "was called "+bad+" times", 1)
		rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, badSpec, source)}, storeypole.VerifyOptions{}), "parse")
	}
}

func TestCore03ScenarioFailsWithModeledPanicAndNonModeledRejection(t *testing.T) {
	requireZ3(t)
	source := `import ("errors"; "net/http"; "strings")
func Dispatch(id int64) bool {
	resp, err := http.Post("https://api.example/charge", "text/plain", strings.NewReader("go"))
	if err != nil {
		panic("network_timeout")
	}
	_ = resp.Body.Close()
	if resp.StatusCode == 503 {
		panic("service_unavailable")
	}
	return id > 0
}
func SoftFail(x int64) (int64, error) {
	if x < 0 {
		return 0, errors.New("negative")
	}
	return x, nil
}
`
	spec := "# faults\n## Permissions\n- Only: `http, alloc`\n## Behavior\n" +
		"### `Dispatch(id: i64) -> bool`\n" +
		"- Given `id > 0`\n- Returns `result == true`\n" +
		"#### Scenario: modeled panic settles so host checks and later calls continue\n" +
		"- Given `http POST \"https://api.example/charge\" -> 503 'retry'`\n" +
		"- When `Dispatch(1)`\n" +
		"- Then `fails with \"service_unavailable\"`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 1 times in last call`\n" +
		"- Given `http POST \"https://api.example/charge\" -> timeout`\n" +
		"- When `Dispatch(2)`\n" +
		"- Then `fails with 'network_timeout'`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 1 times in last call`\n" +
		"- Given `http POST \"https://api.example/charge\" -> 200 'ok'`\n" +
		"- When `Dispatch(3)`\n" +
		"- Then `returns == true`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 1 times in last call`\n" +
		"- Then `http POST \"https://api.example/charge\" was called 3 times`\n" +
		"### `SoftFail(x: i64) -> (i64, error)`\n" +
		"- When `x >= 0`, returns `err == nil and result == x`\n" +
		"- When `x < 0`, returns `err != nil`\n"

	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	if !report.Passed {
		t.Fatalf("modeled panic fails-with scenario failed: %+v", report)
	}

	// Ordinary (T, error) return is a typed value, NOT a modeled failure.
	softSpec := spec + "#### Scenario: ordinary error does not satisfy fails with\n- When `SoftFail(-1)`\n- Then `fails with \"negative\"`\n"
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, softSpec, source)}, storeypole.VerifyOptions{}), "scenario")

	// Wrong fault name fails at scenario (even when service_unavailable is a declared modeled fault).
	wrongFault := spec + "#### Scenario: wrong fault name\n- Given `http POST \"https://api.example/charge\" -> 503 'retry'`\n- When `Dispatch(1)`\n- Then `fails with \"wrong_fault\"`\n"
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, wrongFault, source)}, storeypole.VerifyOptions{}), "scenario")

	// Malformed fails with clauses fail at parse.
	for _, malformed := range []string{"fails with", `fails with ""`, "fails with bare", `fails with b"bytes"`} {
		bad := strings.Replace(spec, `fails with "service_unavailable"`, malformed, 1)
		rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, bad, source)}, storeypole.VerifyOptions{}), "parse")
	}

	// Precondition violation in a nested verified call must NEVER satisfy fails with.
	preCode := `func inner(x int64) int64 { return x }
func Outer(x int64) int64 { return inner(x) }
`
	preSpec := "# precond\n## Behavior\n" +
		"### `Inner(x: i64) -> i64`\n- Given `x > 0`\n- Returns `result == x`\n" +
		"### `Outer(x: i64) -> i64`\n- Given `x > 0`\n- Returns `result == x`\n" +
		"#### Scenario: precondition failure never satisfies fails with\n- When `Outer(0)`\n- Then `fails with \"precondition\"`\n"
	preCodeExported := strings.ReplaceAll(preCode, "inner", "Inner")
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, preSpec, preCodeExported)}, storeypole.VerifyOptions{}), "scenario")

	// Unexpected panic without a matching fails-with expectation still fails proof.
	unexpectedPanicSpec := "# unexpected\n## Behavior\n### `Boom(x: i64) -> i64`\n- Returns `result == x`\n"
	unexpectedPanicCode := `func Boom(x int64) int64 { if x < 0 { panic("boom") }; return x }`
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, unexpectedPanicSpec, unexpectedPanicCode)}, storeypole.VerifyOptions{}), "proof")
}

func TestCore03SimulateImmutableLetInvokesOnce(t *testing.T) {
	requireZ3(t)
	// Stateful function increments a counter in virtual DB on every call.
	source := `import ("bytes"; "encoding/hex"; "os")
func Bump() int64 {
	db, err := os.OpenRoot("db")
	if err != nil { return -1 }
	key := hex.EncodeToString([]byte("n"))
	cur, _ := db.ReadFile(key)
	var next int64 = 1
	buf := []byte("1")
	if bytes.Equal(cur, []byte("1")) {
		next = 2
		buf = []byte("2")
	} else if bytes.Equal(cur, []byte("2")) {
		next = 3
		buf = []byte("3")
	}
	_ = db.WriteFile(key, buf, 0600)
	_ = db.Close()
	return next
}
`
	// If `let first = Bump()` evaluated more than once, checking `first == 1` twice
	// or calling `Bump() == 2` afterward would observe 2 or 3 instead of 1 and 2.
	spec := "# simlet\n## Permissions\n- Only: `db, alloc`\n## Behavior\n" +
		"### `Bump() -> i64`\n" +
		"#### Simulate (3 seeds, seed_start: 10)\n" +
		"- Given `db[\"n\"] is absent`\n" +
		"- `let first = Bump()`\n" +
		"- `first == 1`\n" +
		"- `first > 0`\n" +
		"- `let second = Bump()`\n" +
		"- `second == first + 1`\n" +
		"- `Bump() == 3`\n"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Simulations != 3 {
		t.Fatalf("simulate let binding failed: %+v", report)
	}

	// Reject `let result = ...`, duplicate `let`, `- Given` after `let`, and zero properties at parse.
	for _, tc := range []struct {
		name string
		body string
	}{
		{"let result", "- `let result = Bump()`\n- `result == 1`\n"},
		{"duplicate let", "- `let a = Bump()`\n- `let a = Bump()`\n- `a == 1`\n"},
		{"given after let", "- `let a = Bump()`\n- Given `db[\"n\"] is absent`\n- `a == 1`\n"},
		{"no properties", "- `let a = Bump()`\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := "# simlet\n## Permissions\n- Only: `db, alloc`\n## Behavior\n" +
				"### `Bump() -> i64`\n#### Simulate (2 seeds, seed_start: 1)\n" + tc.body
			rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, bad, source)}, storeypole.VerifyOptions{}), "parse")
		})
	}
}

func TestCore03MultiReceiverSequenceParticipants(t *testing.T) {
	requireZ3(t)
	gatewaySpec := "# checkout/gateway\n## Permissions\n- Only: `pure`\n## Behavior\n" +
		"### `Handle(x: i64) -> i64`\n- Given `x <= 100`\n- Returns `result == x + 1`\n\n" +
		"## Sequence: cross-module checkout\n```mermaid\nsequenceDiagram\n" +
		"    actor Client\n" +
		"    participant Gateway as checkout/gateway\n" +
		"    participant Ledger as billing/ledger\n" +
		"    Client->>Gateway: Handle(10)\n" +
		"    Gateway-->>Client: 11\n" +
		"    Client->>Ledger: Handle(11)\n" +
		"    Ledger-->>Client: 22\n" +
		"```\n"
	ledgerSpec := "# billing/ledger\n## Permissions\n- Only: `pure`\n## Behavior\n" +
		"### `Handle(x: i64) -> i64`\n- Given `0 <= x <= 100`\n- Returns `result == x * 2`\n"

	dir := samplePackage(t, gatewaySpec, "func Handle(x int64) int64 { return x + 1 }")
	writeDependencySpec(t, dir, "ledger/ledger.go", "package ledger\nfunc Handle(x int64) int64 { return x * 2 }\n")
	writeDependencySpec(t, dir, "ledger/ledger.go.v.md", ledgerSpec)

	report := storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{})
	if !report.Passed {
		t.Fatalf("multi-receiver sequence failed: %+v", report)
	}

	// Duplicate participant alias must fail at parse.
	dupSpec := strings.Replace(gatewaySpec, "participant Ledger as billing/ledger", "participant Gateway as billing/ledger", 1)
	writeDependencySpec(t, dir, "sample.go.v.md", dupSpec)
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}), "parse")

	// Missing participant module must fail at dependencies.
	missingSpec := strings.Replace(gatewaySpec, "billing/ledger", "billing/missing", 1)
	writeDependencySpec(t, dir, "sample.go.v.md", missingSpec)
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}), "dependencies")

	// Unbound second receiver in a multi-receiver sequence must fail at dependencies.
	unboundSpec := strings.Replace(gatewaySpec, "    participant Ledger as billing/ledger\n", "", 1)
	writeDependencySpec(t, dir, "sample.go.v.md", unboundSpec)
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}), "dependencies")

	// Ambiguous module name (two specs with `# billing/ledger`) must fail at dependencies.
	writeDependencySpec(t, dir, "sample.go.v.md", gatewaySpec)
	writeDependencySpec(t, dir, "ledger2/ledger.go", "package ledger2\nfunc Handle(x int64) int64 { return x * 2 }\n")
	writeDependencySpec(t, dir, "ledger2/ledger.go.v.md", ledgerSpec)
	rejected(t, storeypole.Verify(t.Context(), []string{filepath.Join(dir, "sample.go.v.md")}, storeypole.VerifyOptions{}), "dependencies")
}

func TestCore03FederationEvidencePermissionAndAmbiguityChecks(t *testing.T) {
	requireZ3(t)
	consumer := "# consumer\n## Permissions\n- Only: `pure`\n## Imports\n- `pricing.rs.v.md`\n## Behavior\n" +
		"### `Value(x: i64) -> i64`\n- Returns `result == x`\n"
	dir := samplePackage(t, consumer, "func Value(x int64) int64 { return x }")
	const foreign = "# pricing\n## Permissions\n- Only: `pure`\n## Behavior\n### `price() -> i64`\n- Returns `result == 1`\n"
	const foreignSrc = "pub fn price() -> i64 { 1 }\n"
	writeDependencySpec(t, dir, "pricing.rs.v.md", foreign)
	writeDependencySpec(t, dir, "pricing.rs", foreignSrc)
	specHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreign)))
	srcHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreignSrc)))

	// Evidence widening permissions beyond consumer ceiling must fail at dependencies.
	widePerm := fmt.Sprintf(
		`{"schema_version":"verifiedmark-report/0.3","profile":"verifiedmark-rust/0.3","passed":true,"stage":"ok","diagnostics":[],"evidence":[{"spec":"pricing.rs.v.md","spec_digest":%q,"core":"verifiedmark-core/0.3","profile":"verifiedmark-rust/0.3","effective_policy":{"permissions":{"mode":"only","capabilities":["http"]},"overflow":"checked"},"checked_inputs":{"pricing.rs":%q},"eligible":true}]}`,
		specHash, srcHash,
	)
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", widePerm)
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), "dependencies")

	// Ambiguous duplicate evidence entries for the same spec must fail at dependencies.
	entry := fmt.Sprintf(`{"spec":"pricing.rs.v.md","spec_digest":%q,"core":"verifiedmark-core/0.3","profile":"verifiedmark-rust/0.3","effective_policy":{"permissions":{"mode":"only","capabilities":["pure"]},"overflow":"checked"},"checked_inputs":{"pricing.rs":%q},"eligible":true}`, specHash, srcHash)
	ambiguous := fmt.Sprintf(`{"schema_version":"verifiedmark-report/0.3","profile":"verifiedmark-rust/0.3","passed":true,"stage":"ok","diagnostics":[],"evidence":[%s,%s]}`, entry, entry)
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", ambiguous)
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), "dependencies")

	// Legacy v0.2 report without evidence[] must fail at dependencies.
	legacy := fmt.Sprintf(`{"schema_version":"verifiedmark-report/0.2","profile":"verifiedmark-rust/0.3","passed":true,"stage":"ok","diagnostics":[],"digests":{"pricing.rs.v.md":%q}}`, specHash)
	writeDependencySpec(t, dir, "pricing.rs.v.md.verified.json", legacy)
	rejected(t, storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}), "dependencies")
}
