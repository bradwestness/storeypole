# Storeypole

Storeypole pairs `*.go.v.md` specifications with ordinary Go source. Run the CLI through `go tool storeypole`. Storeypole generates native tests and verifies the supported [draft Go profile](profiles/go.md) with Go type checking, SSA, and Z3. The [VerifiedMark Core v0.2 spec](https://github.com/bradwestness/verifiedmark/blob/main/SPEC.md) governs the grammar and verification stages. A canonical Go profile and full Core conformance are open work.

## Repository layout

- The root `storeypole` package owns parsing, test generation, and verification. `cmd/storeypole` owns the CLI and generated file handling.
- `examples/refund` is the smallest runnable spec and is the quick-start example.
- `examples/outyet` is the case study. Its publication rule is spec-driven, and its poller and HTTP handler are exercised by deterministic integration tests.
- `docs/` is the source for the GitHub Wiki. Edit Markdown here and let the Publish Wiki workflow mirror the files after a merge to `main`.

## Engineering invariants

- Keep Storeypole as a development tool so checked packages build and run without Storeypole imports. Pair specs with ordinary `.go` files and reserve `*_storeypole_test.go` for generated tests.
- Keep generated output deterministic and commit it alongside the spec. Use `go generate` to refresh it and keep behavior changes in the Markdown or the paired Go implementation.
- Fail closed with explicit diagnostics when generation or verification encounters unsupported constructs. Describe support in terms of the checks that actually run. Reserve conformance claims for behavior demonstrated against the upstream fixtures and required verification stages.
- Use controlled clocks, channels, and fake dependencies for timing and I/O tests. Keep hand-written Go files at or below 500 lines and follow the CI cyclomatic complexity limit of 15.

## Spec-first workflow

1. **Edit the spec first.** Before changing observable behavior in a paired Go implementation, update its `*.go.v.md` with the intended behavior and add examples for boundaries, invalid inputs, and regressions where relevant. Start with a paired spec when introducing a new rule that the current format can express.
2. **Exercise the spec against the existing code.** Regenerate the tests and run the affected package. For a regression, confirm the new example exposes the bug before fixing it. Then implement the change in the paired `.go` file and run the same tests again.
3. **Call out gaps explicitly.** When the current format or implementation cannot express or enforce a rule, describe the gap and use a focused Go test for the behavior. In Outyet, the publication decision belongs in the Markdown table, while request cancellation, retries, and HTTP responses currently belong in integration tests.

## Dogfooding and upstream feedback

- Prefer pairing Storeypole's own deterministic decision, classification, and validation logic with specs when the format fits. Keep independent Go assertions for parser and generator regressions so the generator is exercised against explicit expectations.
- For significant tooling changes, run the changed feature through `go tool storeypole` and a real paired example. Use Refund for the small generation path and Outyet when the change affects the case study or integration workflow. For grammar changes, exercise relevant valid and invalid cases from the [upstream conformance corpus](https://github.com/bradwestness/verifiedmark/tree/main/conformance) and include a minimal regression case for a bug fix.
- After a significant feature, parser or verifier change, or case-study slice, note which spec and command exercised the change and any friction uncovered in the task summary or pull request description. Identify whether the gap is in Storeypole, a future Go profile, or VerifiedMark Core. Capture a minimal fixture or reproduction when possible and track unresolved work in `ROADMAP.md`.
- Follow VerifiedMark's [versioning policy](https://github.com/bradwestness/verifiedmark/blob/main/VERSIONING.md) when preparing upstream changes. Core 0.2 and its published schemas are frozen. Record proposed changes against the appropriate profile or version and respect the user's approval requirements for external posts.

## Verification commands

Run from the repository root. Use `go generate ./...` after spec or generator changes, then check the generated files along with the Go suite.

```sh
bash scripts/check-size.sh
test -z "$(gofmt -l .)"
go vet ./...
go test -race ./...
go tool storeypole generate -check examples/refund/refund.go.v.md
go tool storeypole generate -check examples/outyet/observe.go.v.md
go tool storeypole verify --json ./examples/...
```

CI also runs `gocyclo -over 15` on hand-written Go sources.
