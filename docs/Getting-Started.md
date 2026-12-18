# Getting started

Storeypole runs as a module tool on Go 1.26 or later. The verifier also needs Z3 on `PATH`. Use `-z3` to select a solver executable.

```sh
git clone https://github.com/bradwestness/storeypole.git
cd storeypole
go generate ./...
go test ./...
go tool storeypole verify --json ./examples/...
```

Start with the [refund spec](https://github.com/bradwestness/storeypole/blob/main/examples/refund/refund.go.v.md) and its paired Go implementation. Edit the Markdown first, regenerate the native tests, and run the package tests. Use the verifier when the spec contains contracts in the supported Go profile.

```sh
go tool storeypole parse --json examples/refund/refund.go.v.md
go tool storeypole generate -check examples/refund/refund.go.v.md
```
