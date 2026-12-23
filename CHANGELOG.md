# Changelog

All notable changes to Storeypole are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.6.0] - 2026-12-22

### Added

- Target frozen VerifiedMark `v0.5.0` (`ae513244`): `verifiedmark-core/0.5`, `verifiedmark-report/0.5`, `verifiedmark-ast/0.5`, and `verifiedmark-go/0.4` while preserving backward compatibility for ingesting `v0.2`/`v0.3`/`v0.4` federated attestations.
- Parse and validate `- Unchecked: \`<reason>\`` directives on `## Behavior` exports (rejecting empty, un-backticked, duplicate, and `## Interface`/`## Tests` uses), serialize `unchecked_reason` in AST JSON, and report `summary.unchecked_exports`.
- Enforce Core `0.5` §6.1 no silent prose (requiring at least one postcondition, executable check/diagram, or `- Unchecked: \`<reason>\`` per `## Behavior` export) and §6.5 balanced `bool` coverage (requiring concrete-only `bool` exports to cover both `true` and `false`) at `parse`.
- Support Core `0.5` §6.3 `exists(i, lo, hi, body)`, `count(i, lo, hi, body)`, and `permutation(a, b)` primitives across parse-time arity/binder validation, Z3 SMT lowering, and concrete execution.
- Enforce the Core `0.5` §12 Full-Count Invariant (obligations generated == proved) and implement Stage 10 `vacuity` trivial-stub non-vacuity checks (`true`/`false` for `bool`, `0` for integers, `""` for `string`/`[]byte`) with `witness.kind == "vacuity"`, `summary.stub_checks`, and `## Expect Failure` `- Stage: \`vacuity\`` support.
- Embed `verify-report.v0.5.schema.json`, sync `testdata/verifiedmark/` v0.5 schemas and conformance fixtures (`14_*`, `35..40_*`, `valid_v05_vacuity_and_unchecked.json`, `invalid_v05_stub_checks_exceeds_total.json`), and pin CI and release workflows to frozen VerifiedMark `v0.5.0` (`ae513244`) with `check-shared-execution.py --probe-05 go`.

## [0.5.0] - 2026-12-21

### Added

- Target frozen VerifiedMark `v0.4.0`: `verifiedmark-core/0.4`, `verifiedmark-report/0.4`, `verifiedmark-ast/0.4`, and `verifiedmark-go/0.3`.
- Support dedicated `proc` capability in `## Permissions` (`#94`) and `capProc` capability tracking.
- Support optional `stdin` and `stderr` across inline example tables, `#### Case:`, `#### Scenario:`, and `virtualHost` (`#93`).
- Enforce Core `0.4` parse-time validation for `#### Case:` `returns` vs `returns.<field>` mutual exclusion and `after <param>` parameter validation (`#95`), plus `#### Scenario:` `fs dir`, `proc` call-count, and inbound `http response status == <100..=599>` clauses (`#96`), while preserving strict `## Expect Failure` stage checks (`#97`).
- Embed `verify-report.v0.4.schema.json` and accept both `verifiedmark-report/0.4` (`verifiedmark-core/0.4`) and `verifiedmark-report/0.3` (`verifiedmark-core/0.3`) foreign federation receipts.
- Sync `testdata/verifiedmark/` schemas and conformance fixtures (`13_*`, `30..34_*`, `valid_v04_federation_evidence.json`) and pin CI/release workflows to frozen VerifiedMark `v0.4.0` (`e2b7189c`) with `check-shared-execution.py --probe-04 go`.

## [0.4.0] - 2026-12-19

### Added

- Target frozen VerifiedMark `v0.3.0`: `verifiedmark-core/0.3`, `verifiedmark-report/0.3`, `verifiedmark-ast/0.3`, and `verifiedmark-go/0.2`.
- Emit per-subject `evidence[]` records (`spec`, `spec_digest`, `core`, `profile`, `effective_policy`, `checked_inputs`, `eligible`) alongside `digests` on passing verification reports (`#42`, `#50`).
- Validate `verifiedmark-report/0.3` `evidence[]` on cross-profile `## Imports` attestations (`passed`, `eligible`, `spec_digest`, `core`, `profile`, `checked_inputs`, compatible `effective_policy.overflow`, monotonic permissions subset, and exact `evidence[].artifact.digest` + `artifact.abi` for executable `.wasm` imports), failing closed at `dependencies` on missing, ambiguous, ineligible, stale, policy-mismatched, or substituted artifacts.
- Reject `#### Fuzz (1 runs, ...)` at `parse` when any standard generator (`int`, `bytes`, `ascii`, `buf`) has distinct endpoints after constant substitution, and ensure 1-run singleton fuzz blocks execute exactly once (`#43`).
- Implement scoped HTTP request counts in `#### Scenario:` (`was called <N> times` cumulative including timeouts, and `was called <N> times in last call` preserved across `advance_clock` and failing if no call has run yet), rejecting negative/non-integer counts at `parse` (`#67`).
- Implement modeled invocation failure assertions (`Then fails with "<fault>"` / `'...'`) in `#### Scenario:` for modeled Go string panics so subsequent `Then` host checks and later `When` steps can continue while keeping `(T, error)` as typed values and never allowing infrastructure, unresolved-effect, budget, precondition, or inconclusive errors to satisfy `fails with` (`#68`).
- Implement immutable `let <ident> = <expr>` bindings in `#### Simulate`, evaluating once per seed in lexical order and rejecting `let result = ...`, duplicate bindings, and `- Given` after `let` at `parse` (`#70`).
- Support explicit multi-receiver Mermaid sequence participants (`participant <Alias> as <workspace/module>` / `actor <Alias> as <workspace/module>`), rejecting duplicate aliases at `parse`, resolving bound implementation receivers against workspace modules before export lookup (failing at `dependencies` on missing, ambiguous, or unbound multi-receiver targets), and allowing unbound external callers (`#45`).

### Changed

- Pin upstream VerifiedMark conformance checks in CI and release workflows to frozen VerifiedMark `v0.3.0` (`ba12cc5e6ac998ab6c8b5eb27753b5fff56a3025`) and enable `check-shared-execution.py --probe-03` (11/11 passing).

## [0.3.0] - 2026-12-18

### Added

- Support `## Expect Failure` on `## Behavior` negative specimens in addition to `## Tests`, rejecting imported or bound negative specimens and never allowing solver timeouts, inconclusive results, or runner budget exhaustion to satisfy `## Expect Failure` (4/4 `--probe-core go`).
- Add a pure-Go WebAssembly 1.0 binary decoder and bounded interpreter (`internal/wasmexec`) for import-free scalar (`bool`/`i32`/`i64`/`unit`) `.wasm` modules, validate `extensions.artifact_digests` (`sha256:` and `blake3:`) on trusted `.wasm.v.md`/`.trn.v.md` receipts (including orchestrator receipt arrays), fail closed at `dependencies` on absent/stale/substituted artifacts, and support modularly proving and executing imported Wasm calls from Go specs via `//storeypole:wasm`.
- Model virtual `net` (`net.Dial("tcp", addr)`, `Write`, `io.WriteString`, `io.ReadAll`, `Close`, and deterministic `net tcp` scenario/simulation fixtures) and deterministic single-threaded `async` (`context.Background`, `TODO`, `WithCancel`, `WithTimeout`, `WithDeadline`, `CancelFunc`, `ctx.Err()`, and `sync.WaitGroup` `Add`/`Done`/`Wait`/`Go`) bindings, closing all nine Core §4.2 capabilities.
- Skip heavy Go, Z3, and linter steps inside the required `go` CI job on docs/site-only pull requests while always running full CI on `push` to `main` and on any code, config, or `*.v.md` change.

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

[Unreleased]: https://github.com/bradwestness/storeypole/compare/v0.6.0...HEAD
[0.6.0]: https://github.com/bradwestness/storeypole/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/bradwestness/storeypole/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/bradwestness/storeypole/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/bradwestness/storeypole/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/bradwestness/storeypole/compare/v0.1.2...v0.2.0
[0.1.2]: https://github.com/bradwestness/storeypole/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/bradwestness/storeypole/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/bradwestness/storeypole/releases/tag/v0.1.0
