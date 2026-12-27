# Storeypole Go bindings (`verifiedmark-go/0.4`)

Storeypole targets the upstream [VerifiedMark Go profile](https://github.com/bradwestness/verifiedmark/blob/main/profiles/go.md), `verifiedmark-go/0.4`, on `verifiedmark-core/0.5`. This document defines the Go profile bindings, policies, and verification rules implemented by Storeypole. See the [conformance matrix](../CONFORMANCE.md) for current verification evidence and open work.

## 1. Go artifacts and signatures

- **Spec suffix:** `*.go.v.md`
- **Directory manifest:** `_*.go.v.md` (optional, at most one per directory)
- **Implementation artifact:** Adjacent `<name>.go` (for `## Behavior`) or `<name>_test.go` (for `## Tests`)

Pair `<name>.go.v.md` with `<name>.go` in the same Go package. `## Behavior` binds each declared function or method to its paired Go file under the active build configuration. Every exported package-level function and exported method in a paired Go file requires exactly one behavior declaration, except a standard `Error() string` method on a custom error type (which is still checked for forbidden effects). A verifier rejects any declaration whose implementation is missing from the active build or defined in a different file.

Signature headings use Core's `Name(param: type) -> type` form. Method headings use `Type::Method(self: Type, ...)` for a value receiver or `Type::Method(self: mut Type, ...)` for a mutable pointer receiver, with the receiver first followed by parameters in Go declaration order. Signatures MUST be fixed and non-generic.

`## Interface` declares a spec-only boundary and MUST NOT have a paired `.go` implementation file.

`## Tests` pairs `<name>_test.go.v.md` with `<name>_test.go` and declares zero-argument `bool` or `unit` functions. A Boolean test passes when it returns `true`; a `unit` test passes when it completes without error. `## Expect Failure` is permitted on both `## Behavior` negative specimens and `## Tests` suites; it matches the declared pipeline `Stage` and optional `Contains` substring against the diagnostic message or target. Negative specimens with `## Expect Failure` cannot be imported or bound by other modules, and solver timeouts, inconclusive results, or runner budget exhaustion never satisfy `## Expect Failure`.

## 2. Go values and types

| Spec type | Go type or representation |
| --- | --- |
| `bool` | `bool` |
| `i32` | `int32` |
| `i64`, `int` | `int64` on every build target |
| `f64` | `float64` with IEEE-754 binary64 semantics |
| `string` | Go `string` with byte-indexed semantics |
| `bytes` | `[]byte` with byte-indexed semantics |
| `unit` | No return values |
| `error` | Predeclared `error` interface with nilness semantics |
| Exported named enum | Defined signed integer type with distinct named constants |
| Exported named record | Defined Go struct with scalar, `[]byte`, named enum, or nested record fields |

Type binding uses Go type identity, so native Go `int` fails to bind to spec `int` even on 64-bit targets. String and byte lengths count bytes, including individual UTF-8 bytes.

### 2.1 Errors and typed nils

Use `(T, error)` for a scalar, enum, or record plus a trailing `error`. In postconditions, `result` names the first return value and `err` names the trailing error. A standalone `error` return is named `result`. Tables and cases for `(T, error)` supply both `returns` and `error` bindings; error values use `nil` or `non_nil`.

In Go, boxing any concrete value implementing `error` into the `error` interface preserves its dynamic type and produces a `non_nil` error. This holds for:

- constant typed-nil pointers (`(*E)(nil)`),
- non-constant typed-nil pointer variables (`var e *E; ...; return n, e`), and
- custom pointer or value error structs (`&E{}`, `E{}`).

Only an untyped `nil` interface value produces `err == nil`. Direct equality comparison between two non-nil error values is rejected; contracts and Go code compare errors against `nil`. For a record returned as `(T, error)`, structural invariants apply on the `err == nil` path.

### 2.2 Mutable records and invariants

A parameter such as `c: mut Counter` binds a non-nil `*Counter` where `Counter` is a named record, and makes `old(c.Field)` available in postconditions. The same rules apply to mutable method receivers. Structural invariants declared in `## Invariants` apply on entry, exit, and after mutation, and are evaluated under the specification's effective `Overflow` mode (`checked`, `bv`, or `unbounded`). Enum fields on records also enforce declared enum domain membership on entry, exit, and mutation.

The verifier checks aliasing among mutable record parameters of the same type and reports aliases in counterexample witnesses when aliasing affects the outcome.

## 3. Policies, manifests, and limits

A Go module may place at most one `_*.go.v.md` directory manifest in any directory up to the module root (`go.mod`). Descendant specifications inherit `## Permissions`, `## Limits`, and `## Bindings`:

- **Permissions:** Follow Core's monotonic attenuation rules. Child manifests and leaf specs may only narrow ancestor permissions.
- **Overflow:** Defaults to `checked` when no explicit mode is inherited or declared. An explicit inherited mode carries through descendants and cannot be changed.
  - `checked` proves fixed-width signed arithmetic stays in bounds.
  - `bv` uses two's-complement fixed-width wrapping arithmetic.
  - `unbounded` evaluates integer contracts over mathematical integers while concrete execution uses Go machine arithmetic.
  - Bitwise and shift operators require `checked` or `bv` mode with non-negative shift counts. Signed division and remainder require nonzero divisors in all modes (and guard against `MinInt / -1` in `checked` mode).
- **`Instructions` limit extension:** `## Limits` accepts `- Instructions: <N>` (positive integer) to cap the conservative SSA instruction upper bound established by symbolic execution. Descendant manifests, leaf specs, interface implementations, and imported dependencies may only tighten (`<=`) an ancestor or caller's declared instruction budget.

## 4. Imports, interfaces, and federation

`## Imports` resolves workspace-confined relative paths within the enclosing `go.work` or `go.mod` root. The verifier checks closed-world `## Topology`, acyclic imports, permission attenuation, overflow compatibility, and instruction budget narrowing before proofs run.

- **Modular Go imports:** Cross-package calls to imported Go functions and methods (including `mut` pointer receivers and methods selected via `## Bindings` to `module::Type`) are verified modularly against the imported specification's verified contract. Preconditions are proved at the call site, and postconditions and record invariants are assumed as axioms without inspecting the callee's Go implementation body. Concrete execution runs the linked Go implementation.
- **Interfaces and bindings:** `## Implements` and `## Bindings` overlay module-level and `module::Type` interface contracts and invariants, proving behavioral subtyping across permissions, limits, signatures, preconditions, postconditions, and record invariants.
- **Foreign imports, attestation receipts, and executable Wasm ABI:** Foreign imports require a concrete `## Behavior` boundary with portable types and a passing, matching `verifiedmark-report/0.5` (or `0.4`/`0.3`) attestation with structured `evidence[]` (SHA-256 or BLAKE3) supplied via `--attestations <file>` (single reports, workspace bundles, or `[{"spec", "report"}]` receipt arrays) or a sibling `<spec>.verified.json` sidecar. Supported foreign suffixes are `.rs.v.md` (`verifiedmark-rust/0.5`), `.cs.v.md` (`verifiedmark-dotnet/0.5`), `.wasm.v.md` and `.trn.v.md` (`verifiedmark-wasm/0.5`), `.py.v.md` (`verifiedmark-python/0.4`), and `.ts.v.md` / `.js.v.md` (`verifiedmark-ts/0.4`).
  - For `.wasm.v.md` and `.trn.v.md` imports, the verifier also requires the sibling `<stem>.wasm` binary inside the workspace, validates `evidence[].artifact.digest` (`sha256:` or `blake3:`) and `artifact.abi` (`wasm-core-v1` / `wasm-core-i64`) on the trusted receipt, decodes the import-free WebAssembly 1.0 module with the built-in pure-Go interpreter (`bool`/`i32`/`i64`/`unit` ABI), and fails closed at `dependencies` on absent, ineligible, policy-mismatched, stale, or substituted artifacts.
  - Paired Go code binds calls to verified Wasm exports via an unexported package-level stub annotated with `//storeypole:wasm <module> <export>` (or `<module>::<export>`). SMT proofs verify the Wasm function's preconditions at the call site and assume its verified postconditions; concrete execution runs the verified `.wasm` binary with bounded step limits.
- **Report digests and federation evidence:** Passing `verify --json` reports emit `verifiedmark-report/0.5` with `digests` (`sha256:<64 hex>`), `summary.stub_checks`, `summary.unchecked_exports`, and per-subject `evidence[]` (`spec`, `spec_digest`, `core`, `profile`, `effective_policy`, `checked_inputs`, `eligible`) per `ORACLE.md` §1.3 #7.

## 5. Contracts, executable checks, vacuity, and state machines

Contracts support guarded Boolean expressions (`Given`, `When ... returns`, `Returns`), scalar arithmetic and comparisons, member access, enum `is` / `is not` and `tag`, `old`, bounded `forall`, `exists`, `count`, `permutation`, and `load_u8`. Strings and byte slices support `len`, `is_empty`, `bytes_equal`, `starts_with`, `ends_with`, `contains`, and ASCII character predicates. Report witnesses encode non-UTF-8 strings using a `base64` object.

Every `## Behavior` export must carry at least one postcondition, executable check/diagram, or an explicit `- Unchecked: \`<reason>\`` opt-out directive (Core §6.1), and concrete-only `bool` exports must cover both `true` and `false` outcomes (Core §6.5). After proof, budget, scenario, and simulation stages pass, Stage 10 `vacuity` tests every non-`- Unchecked` `## Behavior` export returning `bool`, `i32`/`i64`/`int`, `string`, or `bytes` against trivial constant stubs (`true`/`false`, `0`, `""`), failing at `stage: "vacuity"` with a `witness` of `kind: "vacuity"` if any constant stub satisfies all declared contracts and concrete checks.

`verify` executes inline example tables, named `#### Case` blocks, virtual host scenarios, Mermaid sequences, closed-world enum state machines, fuzz properties, native test suites, and multi-seed simulations from the paired Go SSA:

- String and byte fixtures resolve `@file("relative/path")` strictly within the specification directory.
- `#### Case` blocks support fenced multiline fixtures (preserving whitespace with LF line endings) as well as `seed` and `stdout` keys matching inline example tables.
- `generate` emits deterministic native Go tests (`*_storeypole_test.go`) for ordinary tables and cases. Examples asserting `seed` or `stdout` execute through `verify`.
- **State machines (`(State, error)`):** Transitions are modeled as `step(State, Event) -> (State, error)` where `err == nil` marks an accepted transition and `err != nil` marks a rejected transition. Verification exhaustively checks the Cartesian product of the declared `State` and `Event` enum constants against the Mermaid `stateDiagram-v2` graph.
- **Fuzzing and simulation:** Fuzzing tests both endpoints of every declared integer range. Multi-seed simulations reset the virtual host per seed and compare the first seed's replay against its original return values, stdout, and executed SSA instruction count.

## 6. Modeled Go capability bindings

The verifier inspects every paired Go file and its reachable callees, rejecting `cgo`, `//go:linkname`, `//go:cgo_*`, `//go:wasmimport`, package `init` functions, package variable initializers, mutable globals, and any unmodeled call or effect.

| Capability | Modeled Go operations |
| --- | --- |
| `alloc` | `errors.New` with literal text, heap allocation or non-pointer boxing of non-zero-sized custom error structs, `string`/`[]byte` conversions, `strings.NewReader`, `io.ReadAll`, `encoding/hex.EncodeToString`, and allocating `fs`/`db` calls (`os.OpenRoot`, `ReadFile`, `WriteFile`) |
| `clock` | `time.Now().Unix()` against the virtual clock (plus pure `time.Unix(sec, nsec)` construction) |
| `rng` | `math/rand/v2.Int64` and `math/rand/v2.Int64N` against the run's seeded generator |
| `io` | `os.Stdout.WriteString` against captured virtual stdout |
| `fs` | `os.OpenRoot(".")` and modeled `(*os.Root).ReadFile`, `WriteFile`, and `Close` against the run's virtual filesystem (workspace-confined relative paths) |
| `db` | `os.OpenRoot("db")` with hex-encoded keys (`encoding/hex.EncodeToString`, optional `k` prefix) and modeled `(*os.Root).ReadFile`, `WriteFile`, and `Close` against the run's virtual key-value store (distinct from the `fs` root) |
| `http` | `net/http.Get`, `net/http.Head`, and `net/http.Post` with `strings.NewReader` bodies, `Response.StatusCode`, `Response.Body.Close()`, and `io.ReadAll(Response.Body)` against virtual HTTP fixtures |
| `net` | `net.Dial("tcp", addr)`, `net.Conn.Write`, `io.WriteString(conn, s)`, `io.ReadAll(conn)`, and `net.Conn.Close` against deterministic virtual socket fixtures (`net tcp '<addr>' -> '<bytes>'` / `-> timeout`, `was called`, `was not called`, `was called with '<bytes>'`); unconfigured or ambient hosts fail closed |
| `async` | Deterministic single-threaded `context.Background`, `context.TODO`, `context.WithCancel`, `context.WithTimeout` (`async, clock`), `context.WithDeadline` (`async, clock`), `CancelFunc`, `ctx.Err()`, and `sync.WaitGroup` (`Add`, `Done`, `Wait`, and `Go(fn)` for static zero-argument package functions), preserving exact replay determinism in `#### Scenario` and `#### Simulate` and proving cancellation and WaitGroup balance in Z3 |

All nine Core §4.2 capabilities (`alloc`, `clock`, `rng`, `io`, `fs`, `db`, `http`, `net`, `async`) have modeled Go bindings. Unmodeled concurrency (`go` statements, channels, closures with captures) and unmodeled network transports fail closed at `capabilities`.

The Go verifier rejects constructs outside its proof and host models. [Conformance matrix](../CONFORMANCE.md)
