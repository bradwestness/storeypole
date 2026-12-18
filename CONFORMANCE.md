# VerifiedMark 0.2.0 conformance

Storeypole implements a [draft Go profile](profiles/go.md). It emits `verifiedmark-ast/0.2` for supported input, checks package declarations, analyzes transitive effects for the supported permissions, and proves supported scalar contracts and checked arithmetic through Go SSA and Z3. Verification emits `verifiedmark-report/0.2` with `extensions.partial_conformance` set to `true`.

## Run the Core parser gate

```sh
go test -v -run '^TestCoreParserConformance$' .
```

This gate compares the portable Core parser's acceptance with all valid and invalid documents from the tagged 0.2.0 release. `storeypole parse --json` selects the portable parser for `.v.md` files and the draft Go parser for `.go.v.md` files. Verification uses the draft Go parser and fails explicitly when a file needs semantics the verifier cannot enforce yet.

## Required verification work

Full Core conformance requires sections 2–12 of the [Core specification](https://github.com/bradwestness/verifiedmark/blob/v0.2.0/SPEC.md). In addition to complete parsing and proof semantics, the remaining work includes inherited policies and dependencies, interfaces and federation, resource budgets, file and fence fixtures, state machines, deterministic scenarios and fuzzing, and seeded simulations. Generated Go tests execute concrete example tables and inline scalar cases, and the verifier checks those examples against the symbolic model. The passing cases cover the implemented profile slice.
