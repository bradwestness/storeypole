# Getting started

Storeypole (`v0.4.0`) runs as a Go 1.26+ module tool so verified Go packages build and ship with zero Storeypole runtime dependencies. Verification uses Z3 on `PATH` (or a solver selected with `-z3`).

- **Package documentation:** [pkg.go.dev/github.com/bradwestness/storeypole/cmd/storeypole](https://pkg.go.dev/github.com/bradwestness/storeypole/cmd/storeypole)
- **Release artifacts & notes:** [GitHub Releases](https://github.com/bradwestness/storeypole/releases)

## Install

In any Go 1.26+ module, add Storeypole as a development tool in `go.mod`:

```sh
go get -tool github.com/bradwestness/storeypole/cmd/storeypole@v0.4.0
go tool storeypole help
```

To install a standalone binary instead:

```sh
go install github.com/bradwestness/storeypole/cmd/storeypole@v0.4.0
```

Install Z3 (for example `apt install z3` or `brew install z3`) when running `verify`, or pass `-z3 /path/to/z3`.

## Pair a specification with Go source

Place `<name>.go.v.md` next to `<name>.go` in the same package and add a `//go:generate` directive in the Go file:

```go
package refund

//go:generate go tool storeypole generate refund.go.v.md

func CanRefund(amount, captured, refunded int64) bool {
	return amount > 0 && refunded >= 0 && refunded <= captured && amount <= captured-refunded
}
```

Write the behavioral contract and example table in `refund.go.v.md` (see [[Spec Format|Spec-Format]] for the full frozen `verifiedmark-go/0.2` grammar), then regenerate native Go tests and run verification:

```sh
go generate ./...
go test ./...
go tool storeypole verify --json ./...
```

`generate` writes deterministic native Go tests into `<name>_storeypole_test.go`. Commit the generated test file alongside the spec so `go test ./...` passes cleanly in fresh checkouts.

## CLI commands

```sh
# Emit canonical verifiedmark-ast/0.3 JSON for a spec or manifest
go tool storeypole parse --json examples/refund/refund.go.v.md

# Fail CI if generated *_storeypole_test.go output is missing or stale
go tool storeypole generate -check examples/refund/refund.go.v.md

# Verify specs, capabilities, instruction budgets, Z3 proofs, FSMs, fuzzing, and scenarios
go tool storeypole verify --json ./examples/...

# Verify with an explicit Z3 path and optional foreign attestation bundle
go tool storeypole verify --json -z3 /usr/bin/z3 -attestations ./attestations.json ./...
```

## Try the repository examples

From a Storeypole checkout:

```sh
git clone https://github.com/bradwestness/storeypole.git
cd storeypole
go generate ./...
go test -race ./...
go tool storeypole verify --json ./examples/... ./internal/...
```

Start with [Refund](https://github.com/bradwestness/storeypole/tree/main/examples/refund) for a minimal pure contract, [Stockroom](https://github.com/bradwestness/storeypole/tree/main/examples/stockroom) for mutable `*Inventory` pointer receivers, [Dispatch](https://github.com/bradwestness/storeypole/tree/main/examples/dispatch) for `(State, error)` Mermaid FSMs and directory manifests, [Checkpoint](https://github.com/bradwestness/storeypole/tree/main/examples/checkpoint) for virtual `fs` scenarios, and [[Outyet Case Study|Outyet-Case-Study]] for a full HTTP service boundary.
