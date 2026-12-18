[![Storeypole Logo](https://raw.githubusercontent.com/bradwestness/storeypole/main/assets/icon.png)](https://storeypole.westness.cc/)

# Storeypole

[Project site](https://storeypole.westness.cc/) · [Wiki](https://github.com/bradwestness/storeypole/wiki)

Storeypole is a Go tool for [VerifiedMark](https://github.com/bradwestness/verifiedmark)-style executable Markdown. It pairs a `*.go.v.md` specification with ordinary Go source, generates native tests, and verifies the supported [draft Go profile](profiles/go.md) using the Go type checker, SSA, and Z3. Checked packages have zero Storeypole runtime dependencies.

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

The module path is `github.com/bradwestness/storeypole`, and the library entry point is `storeypole.Generate`. The CLI lives at `cmd/storeypole`, so consumers can declare it with `go get -tool` once the module is published.

## Case study

[Outyet](examples/outyet/README.md) is a small `net/http` app that monitors a release URL. Its publication rule comes from a Markdown example table. An integration test drives the polling goroutine through retries and checks the HTTP handler's response.

## Supported format

Use a `# <module>` title, one `## Behavior` section, and an exported package-level function heading for each table, such as `` ### `CanRefund(amount: i64, captured: i64, refunded: i64) -> bool` ``. Table columns follow the parameter order and end in `returns`, with an extra `error` column for a trailing error return. The draft supports scalar contracts, constants, checked integer arithmetic, and explicit `pure` or `alloc` permissions. The verifier checks package binding and rejects effects or operations it cannot model.

Reports use the `verifiedmark-report/0.2` shape and mark the supported profile as partial. See [conformance status](CONFORMANCE.md) for the 0.2.0 corpus and verification gaps.
