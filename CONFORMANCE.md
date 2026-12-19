# VerifiedMark conformance

Storeypole targets VerifiedMark `v0.2.4` (`a025b2b8`), implementing `verifiedmark-core/0.2` through the frozen Go profile `verifiedmark-go/0.1` and emitting `verifiedmark-report/0.2` verification reports. Reports still carry `extensions.partial_conformance` because `async`/`net` capability bindings (deferred to `verifiedmark-go/0.2`) and executable cross-profile ABI bindings remain open. Core conformance requires sections 2–12 of the tagged specification. [Storeypole Go bindings](profiles/go.md) · [VerifiedMark Core specification](https://github.com/bradwestness/verifiedmark/blob/v0.2.4/SPEC.md#1-conformance--terminology) · [Frozen Go 0.1 profile](https://github.com/bradwestness/verifiedmark/blob/v0.2.4/profiles/go.md)

| Core area | Checks exercised in Storeypole | Open work |
| --- | --- | --- |
| Parsing and JSON | Accept all 10 valid release fixtures and reject all 23 invalid fixtures. Validate emitted ASTs and verification reports against the v0.2 schemas, emit `digests` (`sha256:<64 hex>`) on passing reports, and check all 11 report fixtures. | Complete structural and typed fixture validation beyond the release corpus. |
| Policies and dependencies | Enforce `_*.go.v.md` manifest ceilings, resolve and modularly verify declared Go imports (functions and methods, including `mut` receivers and `module::Type` bindings), check closed-world topology and cycles, prove module-level and named-type interface refinements and default bindings, and validate SHA-256 and BLAKE3 foreign attestations (`.rs.v.md`, `.cs.v.md`, `.wasm.v.md`, `.trn.v.md`, `.py.v.md`, `.ts.v.md`) via `--attestations` bundles or sibling `.verified.json` sidecars. | Executable cross-profile ABI bindings. |
| Types and proofs | Prove `checked`, `bv`, and `unbounded` integer contracts (including overflow-mode-accurate record invariants), byte-accurate strings and `[]byte`, IEEE-754 values, enum contracts, bounded quantifiers, records with scalar/`[]byte`/enum/nested fields, `old` on mutable record parameters and receivers, and Go `error` nilness (including non-constant typed-nil variables and custom pointer/value error structs). | Additional Go SSA operations (loops/slices/maps) and generic signatures. |
| Capabilities and budgets | Inspect paired files and reachable calls, check declared `Instructions` budgets after proof, and model `alloc`, `clock`, `rng`, `io`, `fs`, `db`, and `http` calls through the virtual host. | Go bindings for `async` and `net` capabilities (deferred to `verifiedmark-go/0.2`). |
| Execution | Execute inline tables, named `#### Case` blocks (including fenced fixtures, `@file`, `seed`, and `stdout`), native Go test specifications, expected failures, closed-world `(State, error)` enum state machines, Mermaid sequences, virtual host scenarios, deterministic fuzzing, and sequential-seed simulations with replay. | Broader host APIs and downstream cases for remaining language constructs. |

## Verification evidence

CI and release workflows run all 10 [upstream frozen `verifiedmark-go/0.1` verdicts](https://github.com/bradwestness/verifiedmark/blob/a025b2b819ebeb2fa2d747ce01bcbe3bc9378dea/conformance/go-verdicts.json) (10/10 passing) and the shared execution corpus (default and `--wide`) pinned to VerifiedMark `v0.2.4` (`a025b2b8`) against a built Storeypole CLI. The corpus covers the shared proof and example boundary, the wide integer boundary (`2^53 + 1`), gate ordering probes (`--probe-gates`), checked overflow and `## Expect Failure` probes (`--probe-core`), custom pointer/value error structs, ambient clock rejection, and typed-nil error cases. Dropping a typed-nil error fails at `proof` with input `0`.

```sh
go test -v -run 'TestCoreParserConformance|TestCoreASTMatchesPublishedSchema|TestVerificationOutputMatchesPublishedSchema' .
go test -race ./...
go tool storeypole generate -check examples/refund/refund.go.v.md
go tool storeypole verify --json ./examples/... ./internal/...
```

Refund exercises conditional contracts, fuzz endpoint cases, and simulation replay. Outyet exercises a multi-call publication scenario. The Go integration tests cover positive and negative cases for interface refinement, modular cross-package imports (including the `(n, nil)`, `(n, (*E)(nil))`, and `(n, &E{})` error boundary and contract-isolation proof), cross-package method linking and `module::Type` bindings, foreign attestation bundles and sidecars, expected failures, state machines, record invariants across all overflow modes, `[]byte` and enum record fields, record mutation and aliasing, instruction budgets, `seed`/`stdout` cases, and virtual clock, RNG, stdout, filesystem, database, and HTTP behavior.

Stockroom proves the invariants and exact field changes of four inventory operations. Dispatch checks every state and event pair and verifies retry scheduling across a declared Go import, topology, and inherited limits. Checkpoint proves byte equality and tests replacement, empty snapshots, and binary content with the virtual filesystem. The command tests exercise JSON handling, `--attestations` bundles, and real file I/O at the application boundary.
