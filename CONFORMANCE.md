# VerifiedMark 0.2.0 conformance

Storeypole implements part of VerifiedMark Core 0.2 through the upstream Go profile draft `verifiedmark-go/0.1`. Reports carry `extensions.partial_conformance`. Core conformance requires sections 2–12 of the tagged specification. [Storeypole Go bindings](profiles/go.md) · [VerifiedMark Core specification](https://github.com/bradwestness/verifiedmark/blob/v0.2.0/SPEC.md#1-conformance--terminology)

| Core area | Checks exercised in Storeypole | Open work |
| --- | --- | --- |
| Parsing and JSON | Accept all 10 valid release fixtures and reject all 23 invalid fixtures. Validate emitted ASTs and verification reports against the v0.2 schemas and check all 11 report fixtures. | Complete structural and typed fixture validation beyond the release corpus. |
| Policies and dependencies | Enforce manifest ceilings, resolve and inline declared Go imports, check closed-world topology and cycles, prove module-level and named-type interface refinements and default bindings, and validate SHA-256 and BLAKE3 foreign attestations. | Executable cross-profile ABI bindings and additional Go method call forms. |
| Types and proofs | Prove checked, bit-vector and mathematical integer contracts, byte-accurate strings and buffers, IEEE-754 values, enum contracts, bounded quantifiers, record invariants, and `old` on a mutable record parameter. | Additional Go SSA operations and record field and wrapper mappings. |
| Capabilities and budgets | Inspect paired files and reachable calls. Check declared instruction budgets after proof. Model virtual stdout, filesystem, database, HTTP, clock, and seeded RNG calls. | Go bindings for structured concurrency and raw networking capabilities. |
| Execution | Execute concrete examples, Markdown fixtures, native Go test specifications, expected failures, closed-world enum state machines, Mermaid sequences, virtual host scenarios, deterministic fuzzing, and sequential-seed simulations with replay. | Broader host APIs, state-machine result representations, and downstream cases for the remaining types and bindings. |

## Verification evidence

CI also runs the [upstream Go draft verdicts](https://github.com/bradwestness/verifiedmark/blob/d0d0dbad4383f195e6b1af2a528d5d14f0034af2/conformance/go-verdicts.json) against a built Storeypole CLI. The corpus includes the shared proof and example pair from VerifiedMark v0.2.2 and the typed nil error cases. Dropping the typed nil error must fail at proof with input 0. Every fixture has an expected verdict and stage, including the paired source and proof failures.

```sh
go test -v -run 'TestCoreParserConformance|TestCoreASTMatchesPublishedSchema|TestVerificationOutputMatchesPublishedSchema' .
go test -race ./...
go tool storeypole generate -check examples/refund/refund.go.v.md
go tool storeypole verify --json ./examples/...
```

Refund exercises conditional contracts, fuzz endpoint cases, and simulation replay. Outyet exercises a multi-call publication scenario. The Go integration tests cover positive and negative cases for interface refinement, linked imports, foreign attestations, expected failures, state machines, record mutation and aliasing, instruction budgets, and virtual clock, RNG, stdout, filesystem, database, and HTTP behavior.

Stockroom proves the invariants and exact field changes of four inventory operations. Dispatch checks every state and event pair and verifies retry scheduling across a declared Go import, topology, and inherited limits. Checkpoint proves byte equality and tests replacement, empty snapshots, and binary content with the virtual filesystem. The command tests exercise JSON handling and real file I/O at the application boundary.
