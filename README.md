[![Storeypole Logo](https://raw.githubusercontent.com/bradwestness/storeypole/main/assets/icon.png)](https://storeypole.westness.cc/)

# Storeypole

[Project site](https://storeypole.westness.cc/) · [Wiki](https://github.com/bradwestness/storeypole/wiki)

Storeypole is a Go tool for [VerifiedMark](https://github.com/bradwestness/verifiedmark)-style executable Markdown. It pairs a `*.go.v.md` specification with ordinary Go source, generates native tests, and verifies the frozen [`verifiedmark-go/0.4` Go profile](profiles/go.md) (`verifiedmark-core/0.5`) using the Go type checker, SSA, and Z3. Checked packages have zero Storeypole runtime dependencies.

## Install

In a Go module using Go 1.26 or newer, add Storeypole as a development tool.

```sh
go get -tool github.com/bradwestness/storeypole/cmd/storeypole@v0.6.0
go tool storeypole help
```

For a standalone command, install via Homebrew (`brew install bradwestness/tap/storeypole`, which includes Z3 automatically) or run `go install github.com/bradwestness/storeypole/cmd/storeypole@v0.6.0` (with Z3 on `PATH` or passed via `-z3`).

## Try the refund example

Run from this checkout with Go 1.26 or newer. Install Z3 on `PATH` for `verify`, or pass `-z3` with its executable path.

```sh
go generate ./...
go test ./...
go tool storeypole generate -check examples/refund/refund.go.v.md
go tool storeypole parse --json examples/refund/refund.go.v.md
go tool storeypole verify --json ./examples/...
```

[`refund.go.v.md`](examples/refund/refund.go.v.md) declares the examples, `refund.go` implements `CanRefund`, and `refund_storeypole_test.go` holds the generated tests. The `//go:generate` directive invokes the Storeypole command declared in `go.mod`. Check in the generated file so `go test` works in a fresh checkout. `generate -check` reports missing or stale output in CI.

The module path is `github.com/bradwestness/storeypole`, and the library entry point is `storeypole.Generate`.

## Example apps

- [Outyet](examples/outyet/README.md) monitors a release URL. It specifies the publication rule and tests the poller and HTTP handler through deterministic integration tests.
- [Stockroom](examples/stockroom/README.md) tracks inventory, reservations, and shipments using mutable record invariants.
- [Dispatch](examples/dispatch/README.md) replays delivery jobs using a closed-world state machine, a linked retry policy, and inherited limits.
- [Checkpoint](examples/checkpoint/README.md) saves and compares binary snapshots with virtual filesystem scenarios.

## Supported format

Use a `# <module>` title, one `## Behavior` section, and an exported package-level function heading for each table, such as `` ### `CanRefund(amount: i64, captured: i64, refunded: i64) -> bool` ``. Table columns follow the parameter order. Add `returns` for a value return and `error` for a trailing error. The `verifiedmark-go/0.4` profile (`verifiedmark-core/0.5`) supports scalar and record contracts, quantifiers (`forall`, `exists`, `count`, `permutation`), explicit `- Unchecked:` opt-outs, Stage 10 trivial-stub non-vacuity checks, inherited policies, and executable cases, scenarios, fuzzing, and simulations. String and byte examples can use spec-local files and fenced case values. [Go profile](profiles/go.md)

Reports use `verifiedmark-report/0.5` with per-subject federation `evidence[]`, `summary.stub_checks`, and `summary.unchecked_exports`, and carry `extensions.partial_conformance` while broader Go SSA coverage (loops, slices, maps, generics) and non-Wasm foreign runtime ABI bridges remain open. See [conformance status](CONFORMANCE.md) for the frozen VerifiedMark `v0.5.0` corpus and remaining gaps.

## Development checks

Storeypole's [spec discovery rules](internal/specfile/names.go.v.md) and [instruction-budget comparison](internal/budget/instructions.go.v.md) have paired specifications. CI checks their generated tests and verifies their contracts alongside the examples.

Run `golangci-lint run` with v2.16.0, the version pinned in CI. The configuration enables Staticcheck, the standard Go analyzers, and selected Revive rules. It caps cyclomatic complexity at 15, cognitive complexity at 20, and production function length at 100 lines excluding comments or 55 statements. `bash scripts/check-size.sh` enforces 500 lines per hand-written Go file. [Lint configuration](.golangci.yml)
