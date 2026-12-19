# Storeypole

Storeypole (`v0.4.0`) is the Go verifier and native test generator for [VerifiedMark](https://verifiedmark.westness.cc/). It pairs `*.go.v.md` specifications with ordinary, zero-dependency Go source under `verifiedmark-core/0.3` and the frozen [`verifiedmark-go/0.2`](https://github.com/bradwestness/verifiedmark/blob/v0.3.0/profiles/go.md) profile (VerifiedMark `v0.3.0`).

- **Project site:** [storeypole.westness.cc](https://storeypole.westness.cc/)
- **Package docs:** [pkg.go.dev/github.com/bradwestness/storeypole/cmd/storeypole](https://pkg.go.dev/github.com/bradwestness/storeypole/cmd/storeypole)
- **Releases:** [github.com/bradwestness/storeypole/releases](https://github.com/bradwestness/storeypole/releases)
- **Frozen Go profile:** [`verifiedmark-go/0.2`](https://github.com/bradwestness/verifiedmark/blob/v0.3.0/profiles/go.md) ([Storeypole bindings](https://github.com/bradwestness/storeypole/blob/main/profiles/go.md))
- **Conformance matrix:** [`CONFORMANCE.md`](https://github.com/bradwestness/storeypole/blob/main/CONFORMANCE.md)

## Quick start

Add Storeypole `v0.4.0` as a Go 1.26+ development tool so checked packages carry zero Storeypole runtime dependencies:

```sh
go get -tool github.com/bradwestness/storeypole/cmd/storeypole@v0.4.0
go generate ./...
go test ./...
go tool storeypole verify --json ./...
```

## Wiki guides

- [[Getting Started|Getting-Started]] — Install Storeypole `v0.4.0`, pair specs with Go packages, run `generate`, `parse`, and `verify`, and wire CI checks.
- [[Spec Format|Spec-Format]] — Complete `verifiedmark-go/0.2` reference: signatures, fixed-width types, `(T, error)` and typed nils, `mut` receivers, directory manifests, `Instructions` budgets, modeled Go capabilities, and executable checks.
- [[Outyet Case Study|Outyet-Case-Study]] — Walkthrough of the spec-driven release monitor and deterministic Go integration tests.
- [[Conformance|Conformance]] — Frozen VerifiedMark `v0.3.0` coverage, `verifiedmark-go/0.2` verdicts (10/10), shared execution corpus (`--probe-03` 11/11), and remaining partial-conformance items.

## Example applications

- [Refund](https://github.com/bradwestness/storeypole/tree/main/examples/refund) — Checked `int64` refund boundary, constants, fuzz endpoints, and multi-seed simulation replay.
- [Outyet](https://github.com/bradwestness/storeypole/tree/main/examples/outyet) — Release URL poller pairing a pure publication rule with deterministic HTTP integration tests.
- [Stockroom](https://github.com/bradwestness/storeypole/tree/main/examples/stockroom) — Mutable `*Inventory` pointer receivers with `## Invariants` and `old(...)` postconditions.
- [Dispatch](https://github.com/bradwestness/storeypole/tree/main/examples/dispatch) — Closed-world `(State, error)` Mermaid `stateDiagram-v2` FSM, `_dispatch.go.v.md` directory manifest (`Instructions: 100`), and modular Go imports.
- [Checkpoint](https://github.com/bradwestness/storeypole/tree/main/examples/checkpoint) — Byte-accurate `[]byte` equality and virtual `fs` capability scenarios.

## VerifiedMark ecosystem

Storeypole shares `verifiedmark-core/0.3` and `verifiedmark-report/0.3` with five sibling verifiers:

| Verifier | Target | Profile | Site |
| --- | --- | --- | --- |
| **Terrane** | WebAssembly (`*.wasm.v.md`) | `verifiedmark-wasm/0.3` | [terrane.westness.cc](https://terrane.westness.cc/) |
| **Floorplan** | .NET / C# (`*.cs.v.md`) | `verifiedmark-dotnet/0.3` | [floorplan.westness.cc](https://floorplan.westness.cc/) |
| **Plimsoll** | Rust (`*.rs.v.md`) | `verifiedmark-rust/0.3` | [plimsoll.westness.cc](https://plimsoll.westness.cc/) |
| **Antivenin** | Python (`*.py.v.md`) | `verifiedmark-python/0.2` | [antivenin.westness.cc](https://antivenin.westness.cc/) |
| **Storeypole** | Go (`*.go.v.md`) | `verifiedmark-go/0.2` | [storeypole.westness.cc](https://storeypole.westness.cc/) |
| **Portafilter** | TypeScript / JS (`*.ts.v.md`) | `verifiedmark-ts/0.2` | [portafilter.westness.cc](https://portafilter.westness.cc/) |
