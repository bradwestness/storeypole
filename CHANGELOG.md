# Changelog

All notable changes to Storeypole are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.2.0] - 2026-12-18

### Added

- Emit `digests` (`sha256:<64 hex>`) for verified relative specification paths in passing `verifiedmark-report/0.2` verification reports per `ORACLE.md` §1.3 #7.
- Support `--attestations <file>` on `storeypole verify` (and `VerifyOptions.Attestations`) to validate orchestrator attestation bundles alongside sibling `<spec>.verified.json` sidecars.
- Recognize `.py.v.md` (`verifiedmark-python/0.1`), `.ts.v.md` (`verifiedmark-ts/0.1`), and `.trn.v.md` (`verifiedmark-wasm/0.2`) foreign import profiles.
- Support non-constant typed-nil variables boxed into `error` and custom pointer/value error structs (`&E{}`, `E{}`), with a multi-package integration test verifying `(n, nil)`, `(n, (*E)(nil))`, and `(n, &E{})` across a separately verified package boundary.
- Enable cross-package method linking, including `## Bindings` to `module::Type` and `mut` pointer receivers.
- Support `[]byte` and named enum fields in modeled Go records.
- Support `seed` and `stdout` keys (including fenced `stdout` fixtures) in `#### Case` blocks matching inline example tables.
- Document all modeled `verifiedmark-go/0.1` capability bindings (`alloc`, `clock`, `rng`, `io`, `fs`, `db`, `http`), `_*.go.v.md` manifests, the `Instructions` limit extension, `(State, error)` state machines, and `async`/`net` deferral to `0.2` in `profiles/go.md`.
- Add tag-triggered `.github/workflows/release.yml` workflow verifying CI and conformance before creating GitHub Releases from `CHANGELOG.md`.

### Changed

- Pin CI and release verification to VerifiedMark `v0.2.4` (`a025b2b8`) with frozen `verifiedmark-go/0.1` (all 10/10 Go verdicts) and shared execution checks (default and `--wide`).
- Verify cross-package imported Go calls modularly against the imported specification's verified contract rather than inlining the callee's Go SSA body.

### Fixed

- Honor each specification's effective `Overflow` mode (`checked`, `bv`, `unbounded`) in `recordInvariant.compile` and concrete record invariant checks instead of hardcoding `checked`.

## [0.1.2] - 2026-12-18

### Fixed

- Preserve a typed nil pointer's dynamic type when boxed into Go's `error` interface in both SMT proofs and concrete execution.

### Changed

- Pin CI to the upstream VerifiedMark Go draft corpus including the typed-nil and collapsed-error verdict vectors.

## [0.1.1] - 2026-12-18

### Added

- Add `examples/stockroom`, `examples/dispatch`, and `examples/checkpoint` VerifiedMark example applications.
- Dogfood Storeypole specs for `internal/specfile` discovery rules and `internal/budget` instruction-budget narrowing.
- Run upstream VerifiedMark Go profile verdict vectors and shared execution checks in CI.

## [0.1.0] - 2026-12-18

### Added

- Initial Storeypole release with VerifiedMark Core v0.2 parser, AST/report schema validation, native Go test generator (`storeypole generate`), and Z3-backed Go SSA verifier (`storeypole verify`).
- Support for `checked`, `bv`, and `unbounded` arithmetic, strings and `[]byte`, IEEE-754 floats, named enums, mutable records with aliasing checks, interface refinement, closed-world state machines, Mermaid sequences, virtual host scenarios, fuzzing, and deterministic multi-seed simulation replay.
- Quick-start `examples/refund` and case-study `examples/outyet` examples, project site, and GitHub Wiki documentation.

[Unreleased]: https://github.com/bradwestness/storeypole/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/bradwestness/storeypole/compare/v0.1.2...v0.2.0
[0.1.2]: https://github.com/bradwestness/storeypole/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/bradwestness/storeypole/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/bradwestness/storeypole/releases/tag/v0.1.0
