# Conformance

Storeypole `v0.6.0` targets frozen VerifiedMark `v0.5.0` (`ae513244`), implementing `verifiedmark-core/0.5` through the frozen Go profile [`verifiedmark-go/0.4`](https://github.com/bradwestness/verifiedmark/blob/v0.5.0/profiles/go.md) and emitting `verifiedmark-report/0.5` verification reports with `sha256:` spec digests, `summary.stub_checks`, `summary.unchecked_exports`, and per-subject federation `evidence[]`.

Reports continue to carry `extensions.partial_conformance` while broader Go SSA coverage (loops, slices, maps, generics) and non-Wasm foreign runtime ABI bridges remain open. Track full details in [`CONFORMANCE.md`](https://github.com/bradwestness/storeypole/blob/main/CONFORMANCE.md).

- **VerifiedMark Core v0.5.0:** [`SPEC.md`](https://github.com/bradwestness/verifiedmark/blob/v0.5.0/SPEC.md)
- **Frozen Go 0.4 profile:** [`profiles/go.md`](https://github.com/bradwestness/verifiedmark/blob/v0.5.0/profiles/go.md)
- **Package docs & releases:** [pkg.go.dev](https://pkg.go.dev/github.com/bradwestness/storeypole/cmd/storeypole) · [GitHub Releases](https://github.com/bradwestness/storeypole/releases)

## Coverage summary

| Core area | Implemented & verified in Storeypole `v0.6.0` | Open work |
| --- | --- | --- |
| **Parsing & JSON** | Accepts all 14 valid and rejects all 40 invalid Core fixtures (including `- Unchecked: \`<reason>\``, no silent prose, balanced concrete-only `bool` examples, and `exists`/`count`/`permutation` arity & binder checks); validates emitted ASTs (`verifiedmark-ast/0.5`) and reports (`verifiedmark-report/0.5`) against published v0.5 JSON Schemas; populates `digests` (`sha256:<64 hex>`) and per-subject `evidence[]` on passing reports; checks all 16 report fixtures. | Structural and typed fixture validation beyond the release corpus. |
| **Policies & dependencies** | Enforces `_*.go.v.md` manifest ceilings; modularly verifies declared Go imports (functions, methods, `mut` receivers, `module::Type` bindings); checks closed-world `## Topology` and cycles; proves `## Implements` and `## Bindings` refinements; validates SHA-256 and BLAKE3 `verifiedmark-report/0.5`, `0.4`, and `0.3` `evidence[]` foreign attestations via `-attestations` bundles (workspace reports or receipt arrays) or `.verified.json` sidecars; verifies `evidence[].artifact.digest` + `artifact.abi` (`wasm-core-v1`/`wasm-core-i64`) and proves & executes import-free `.wasm` binaries via a pure-Go WebAssembly 1.0 interpreter (`//storeypole:wasm`). | Executable cross-profile ABI bridges for non-Wasm native runtimes. |
| **Types, proofs, & vacuity** | Proves `checked`, `bv`, and `unbounded` integer contracts (including overflow-mode-accurate record invariants), byte-accurate `string` and `[]byte`, IEEE-754 `float64`, enums, bounded `forall`/`exists`/`count` and `permutation(a, b)`, nested/`[]byte`/enum records, `old(...)` on mutable parameters/receivers with alias checking, and Go `error` nilness (including non-constant typed-nil variables and custom pointer/value error structs). Upholds the Full-Count Invariant and runs Stage 10 `vacuity` trivial-stub refutation across non-`- Unchecked` `## Behavior` exports. | Additional Go SSA constructs (loops, slices, maps) and generic signatures. |
| **Capabilities & budgets** | Inspects paired files and reachable callees; enforces `- Instructions: <N>` budgets after proof; models Core §4.2 capabilities (`alloc`, `clock`, `rng`, `io`, `fs`, `proc`, `db`, `http`, `net`, and `async`) through the virtual host. | Broader stdlib APIs for `net`, `proc`, and structured concurrency beyond the modeled subset. |
| **Execution** | Executes inline tables, `#### Case` blocks (fenced fixtures, `@file`, `seed`, `stdin`, `stdout`, `stderr`), native `## Tests`, `## Expect Failure` (including `Stage: vacuity`) on both `## Behavior` negative specimens and `## Tests` suites, closed-world `(State, error)` Mermaid `stateDiagram-v2` FSMs, multi-receiver Mermaid sequences (`participant`/`actor <Alias> as <workspace/module>`), virtual host scenarios (including scoped HTTP call counts, `Then fails with` modeled panic assertions, virtual TCP sockets, `context` cancellation/deadlines, and deterministic `sync.WaitGroup` tasks), deterministic fuzzing (including 1-run endpoint validation), and sequential-seed simulations with immutable `let` bindings and replay. | Broader host APIs and remaining language constructs. |

## Verification evidence

CI and release workflows pin frozen VerifiedMark `v0.5.0` (`ae5132446998ae684436a29dc481da227708d18f`) and verify a freshly built Storeypole CLI against:

1. **Upstream frozen `verifiedmark-go/0.4` verdicts:** **10/10 passing** via `check-go-verdicts.py` (covering fixed-width bindings, `(T, error)`, typed-nil pointers, custom pointer/value error structs, ambient clock rejection, byte length, and mutable records).
2. **Shared execution corpus:** Passing via `check-shared-execution.py go` in default, `--wide` (`2^53 + 1`), `--probe-gates`, `--probe-core`, `--probe-03`, `--probe-04`, and `--probe-05` modes.
3. **Repository self-verification:** `go tool storeypole verify --json ./examples/... ./internal/...` checks 9 paired specs across examples and internal packages (188 proofs, 1 state machine, 30 fuzz runs, 2 simulations, 79 examples, 14/14 stub checks), and `generate -check` verifies all 9 generated `*_storeypole_test.go` suites.

```sh
go test -v -run 'TestCoreParserConformance|TestCoreASTMatchesPublishedSchema|TestVerificationOutputMatchesPublishedSchema' .
go test -race ./...
go tool storeypole verify --json ./examples/... ./internal/...
```
