# Conformance

Storeypole `v0.3.0` targets VerifiedMark `v0.2.4` (`a025b2b8`), implementing `verifiedmark-core/0.2` through the frozen Go profile [`verifiedmark-go/0.1`](https://github.com/bradwestness/verifiedmark/blob/v0.2.4/profiles/go.md) and emitting `verifiedmark-report/0.2` verification reports with `sha256:` spec digests.

Reports continue to carry `extensions.partial_conformance` while broader Go SSA coverage (loops, slices, maps, generics) and non-Wasm foreign runtime ABI bridges remain open. Track full details in [`CONFORMANCE.md`](https://github.com/bradwestness/storeypole/blob/main/CONFORMANCE.md).

- **VerifiedMark Core v0.2.4:** [`SPEC.md`](https://github.com/bradwestness/verifiedmark/blob/v0.2.4/SPEC.md)
- **Frozen Go 0.1 profile:** [`profiles/go.md`](https://github.com/bradwestness/verifiedmark/blob/v0.2.4/profiles/go.md)
- **Package docs & releases:** [pkg.go.dev](https://pkg.go.dev/github.com/bradwestness/storeypole/cmd/storeypole) · [GitHub Releases](https://github.com/bradwestness/storeypole/releases)

## Coverage summary

| Core area | Implemented & verified in Storeypole `v0.3.0` | Open work |
| --- | --- | --- |
| **Parsing & JSON** | Accepts all 10 valid and rejects all 23 invalid Core v0.2 release fixtures; validates emitted ASTs and reports against published v0.2 JSON Schemas; populates `digests` (`sha256:<64 hex>`) on passing reports; checks all 11 report fixtures. | Structural and typed fixture validation beyond the release corpus. |
| **Policies & dependencies** | Enforces `_*.go.v.md` manifest ceilings; modularly verifies declared Go imports (functions, methods, `mut` receivers, `module::Type` bindings); checks closed-world `## Topology` and cycles; proves `## Implements` and `## Bindings` refinements; validates SHA-256 and BLAKE3 foreign attestations via `-attestations` bundles (workspace reports or receipt arrays) or `.verified.json` sidecars; verifies `extensions.artifact_digests` and proves & executes import-free `.wasm` binaries via a pure-Go WebAssembly 1.0 interpreter (`//storeypole:wasm`). | Executable cross-profile ABI bridges for non-Wasm native runtimes. |
| **Types & proofs** | Proves `checked`, `bv`, and `unbounded` integer contracts (including overflow-mode-accurate record invariants), byte-accurate `string` and `[]byte`, IEEE-754 `float64`, enums, bounded `forall`, nested/`[]byte`/enum records, `old(...)` on mutable parameters/receivers with alias checking, and Go `error` nilness (including non-constant typed-nil variables and custom pointer/value error structs). | Additional Go SSA constructs (loops, slices, maps) and generic signatures. |
| **Capabilities & budgets** | Inspects paired files and reachable callees; enforces `- Instructions: <N>` budgets after proof; models all nine Core §4.2 capabilities (`alloc`, `clock`, `rng`, `io`, `fs`, `db`, `http`, `net`, and `async`) through the virtual host. | Broader stdlib APIs for `net` and structured concurrency beyond the modeled subset. |
| **Execution** | Executes inline tables, `#### Case` blocks (fenced fixtures, `@file`, `seed`, `stdout`), native `## Tests`, `## Expect Failure` on both `## Behavior` negative specimens and `## Tests` suites, closed-world `(State, error)` Mermaid `stateDiagram-v2` FSMs, Mermaid sequences, virtual host scenarios (including virtual TCP sockets, `context` cancellation/deadlines, and deterministic `sync.WaitGroup` tasks), deterministic fuzzing, and sequential-seed simulations with replay. | Broader host APIs and remaining language constructs. |

## Verification evidence

CI and release workflows pin VerifiedMark `v0.2.4` (`a025b2b819ebeb2fa2d747ce01bcbe3bc9378dea`) and verify a freshly built Storeypole CLI against:

1. **Upstream frozen `verifiedmark-go/0.1` verdicts:** **10/10 passing** via `check-go-verdicts.py` (covering fixed-width bindings, `(T, error)`, typed-nil pointers, custom pointer/value error structs, ambient clock rejection, byte length, and mutable records).
2. **Shared execution corpus:** Passing via `check-shared-execution.py go` in default, `--wide` (`2^53 + 1`), `--probe-gates`, and `--probe-core` modes.
3. **Repository self-verification:** `go tool storeypole verify --json ./examples/... ./internal/...` checks 9 paired specs across examples and internal packages (188 proofs, 1 state machine, 30 fuzz runs, 2 simulations, 79 examples), and `generate -check` verifies all 9 generated `*_storeypole_test.go` suites.

```sh
go test -v -run 'TestCoreParserConformance|TestCoreASTMatchesPublishedSchema|TestVerificationOutputMatchesPublishedSchema' .
go test -race ./...
go tool storeypole verify --json ./examples/... ./internal/...
```
