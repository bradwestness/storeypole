# Spec format (`verifiedmark-go/0.4`)

Storeypole (`v0.6.0`) implements frozen `verifiedmark-core/0.5` and the frozen upstream Go profile [`verifiedmark-go/0.4`](https://github.com/bradwestness/verifiedmark/blob/v0.5.0/profiles/go.md) (VerifiedMark `v0.5.0`). See the repository's [Go bindings reference](https://github.com/bradwestness/storeypole/blob/main/profiles/go.md) and [`CONFORMANCE.md`](https://github.com/bradwestness/storeypole/blob/main/CONFORMANCE.md) for verification details.

## 1. Files and signatures

- **Behavior spec:** `<name>.go.v.md` paired with adjacent `<name>.go` in the same package.
- **Directory manifest:** `_*.go.v.md` (optional, at most one per directory up to the enclosing `go.mod` or `go.work` root).
- **Test spec:** `<name>_test.go.v.md` with `## Tests` paired with adjacent `<name>_test.go`.
- **Interface spec:** `## Interface` declares a spec-only boundary and MUST NOT have a paired `.go` file.
- **Generated tests:** `go generate` emits deterministic `<name>_storeypole_test.go` files.

Every exported package-level function and exported method in a paired `<name>.go` file MUST have exactly one declaration under `## Behavior`, except a standard `Error() string` method on a custom error type (which is still checked for forbidden effects). Signatures MUST be fixed and non-generic:

- Package functions: `` ### `Name(param: type) -> type` ``
- Value-receiver methods: `` ### `Type::Method(self: Type, ...) -> type` ``
- Mutable pointer-receiver methods: `` ### `Type::Method(self: mut Type, ...) -> type` ``

```markdown
# dispatch/workflow

## Behavior

### `Step(state: State, event: Event) -> (State, error)`

- Returns `(err != nil) implies result == state`
- When `event is Start and (state is Queued or state is Waiting)`, returns `err == nil and result is Running`

| state | event | returns | error |
| --- | --- | --- | --- |
| Queued | Start | Running | nil |
| Queued | Deliver | Queued | non_nil |
```

## 2. Go value bindings

Type binding uses **Go type identity**:

| Spec type | Go representation |
| --- | --- |
| `bool` | `bool` |
| `i32` | `int32` |
| `i64`, `int` | `int64` on every build target |
| `f64` | `float64` (IEEE-754 binary64) |
| `string` | Go `string` (byte-indexed length and comparison) |
| `bytes` | `[]byte` (byte-indexed length and comparison) |
| `unit` | No return values |
| `error` | Predeclared Go `error` interface (nilness semantics) |
| Named enum | Defined signed integer type with distinct named constants |
| Named record | Defined struct with scalar, `[]byte`, named enum, or nested record fields |

Native Go `int` fails to bind to spec `int` even on 64-bit targets. String and byte lengths count bytes, including individual UTF-8 bytes.

### Errors and typed nils

- `(T, error)` binds a value and trailing `error`. Postconditions refer to `result` and `err`; tables and cases supply both `returns` and `error` (`nil` or `non_nil`). A standalone `error` return is named `result` and uses `returns`.
- Boxing any concrete value implementing `error` into the `error` interface preserves its dynamic type and yields `non_nil`, including constant typed-nil pointers (`(*E)(nil)`), non-constant typed-nil pointer variables, and custom pointer or value error structs (`&E{}`, `E{}`).
- Only an untyped `nil` interface value satisfies `err == nil`.
- For a record returned as `(T, error)`, structural invariants apply on the `err == nil` path.

### Mutable records and invariants

- `mut T` binds a non-nil `*T` parameter or mutable pointer receiver (`Type::Method(self: mut Type, ...)`).
- Declared `## Invariants` apply on entry, exit, and after mutation under the effective `Overflow` mode. Enum fields enforce declared enum domain membership on entry, exit, and mutation.
- Postconditions read post-call fields through the parameter name and entry values via `old(...)` (e.g., `old(bin.OnHand)`).
- The verifier tracks aliasing across mutable record parameters of the same type and reports aliases in counterexample witnesses when relevant.

## 3. Policies, manifests, and limits

Directory manifests (`_*.go.v.md`) propagate `## Permissions`, `## Limits`, and `## Bindings` monotonically to descendants:

- **Permissions:** Descendants may only narrow ancestor permissions.
- **Overflow:** Defaults to `checked` when not inherited or declared. Explicit inherited modes cannot be changed.
  - `checked` proves fixed-width signed arithmetic stays within bounds (and guards `MinInt / -1`).
  - `bv` uses fixed-width two's-complement wrapping semantics.
  - `unbounded` evaluates integer contracts over mathematical integers while concrete execution uses native Go values.
- **`Instructions` budget extension:** `## Limits` accepts `- Instructions: <N>` (positive integer) to cap the conservative symbolic SSA instruction count checked at the `budget` stage. Descendants, implementations, and imports MUST monotonically narrow (`<=`) declared budgets.

## 4. Modeled Go capability bindings

Storeypole inspects every paired Go file and its reachable callees, rejecting `cgo`, `//go:linkname`, `//go:cgo_*`, `//go:wasmimport`, package `init()` functions, package variable initializers, mutable globals, and any unmodeled call or effect.

| Capability | Modeled Go operations (`verifiedmark-go/0.4`) |
| --- | --- |
| `alloc` | `errors.New` with literal text, heap allocation or boxing of non-zero-sized custom error structs, `string`/`[]byte` conversions, `strings.NewReader`, `io.ReadAll`, `encoding/hex.EncodeToString`, and allocating `fs`/`db` calls |
| `clock` | `time.Now().Unix()` against the virtual clock |
| `rng` | `math/rand/v2.Int64` and `math/rand/v2.Int64N` against the seeded generator |
| `io` | `os.Stdout.WriteString` against captured virtual stdout |
| `fs` | `os.OpenRoot(".")` and `(*os.Root).ReadFile`, `WriteFile`, and `Close` against the virtual filesystem |
| `db` | `os.OpenRoot("db")` with hex-encoded keys and `(*os.Root).ReadFile`, `WriteFile`, and `Close` against the virtual key-value store |
| `http` | `net/http.Get`, `net/http.Head`, and `net/http.Post` with `strings.NewReader` bodies, `Response.StatusCode`, `Response.Body.Close()`, and `io.ReadAll(Response.Body)` against virtual HTTP fixtures |
| `net` | `net.Dial("tcp", addr)`, `net.Conn.Write`, `io.WriteString(conn, s)`, `io.ReadAll(conn)`, and `net.Conn.Close` against deterministic `net tcp` virtual socket fixtures; unconfigured or ambient hosts fail closed |
| `async` | Deterministic single-threaded `context` (`Background`, `TODO`, `WithCancel`, `WithTimeout`, `WithDeadline`, `CancelFunc`, `ctx.Err()`) and `sync.WaitGroup` (`Add`, `Done`, `Wait`, `Go`), preserving exact replay determinism and proving cancellation and WaitGroup balance in Z3 |

All nine Core §4.2 capabilities (`alloc`, `clock`, `rng`, `io`, `fs`, `db`, `http`, `net`, `async`) have modeled Go bindings. Unmodeled concurrency (`go` statements, channels, closures with captures) and unmodeled network transports fail closed at `capabilities`.

## 5. Imports, interfaces, and executable checks

- **Modular Go imports & topology:** `## Imports`, `## Topology`, `## Implements`, and `## Bindings` (including `module::Type`) enforce workspace confinement, acyclic graphs, monotonic permissions/budgets, behavioral subtyping, and modular contract verification at cross-package call sites.
- **Foreign imports, digests, & executable Wasm ABI:** Foreign imports (`.rs.v.md`, `.cs.v.md`, `.wasm.v.md`, `.trn.v.md`, `.py.v.md`, `.ts.v.md`) require a passing `verifiedmark-report/0.5` (or `0.4`/`0.3`) attestation with structured `evidence[]` matching the foreign spec digest (`sha256:` or `blake3:`) via `-attestations <file>` (single reports, workspace bundles, or receipt arrays) or a sibling `<spec>.verified.json` sidecar. `.wasm.v.md`/`.trn.v.md` imports also validate `evidence[].artifact.digest` and `artifact.abi` (`wasm-core-v1` / `wasm-core-i64`) against the sibling `.wasm` binary and support modularly proving and executing import-free scalar WebAssembly 1.0 exports via `//storeypole:wasm`. Passing Go reports emit `verifiedmark-report/0.5` with `digests` (`sha256:<64 hex>`), `summary.stub_checks`, `summary.unchecked_exports`, and per-subject `evidence[]`.
- **Executable verification:** `verify` executes inline example tables, named `#### Case` blocks (including fenced multiline fixtures, spec-local `@file("...")`, `seed`, and `stdout`), closed-world `(State, error)` Mermaid `stateDiagram-v2` state machines, multi-receiver Mermaid sequences (`participant`/`actor <Alias> as <workspace/module>`), `#### Scenario` (including scoped HTTP call counts and `Then fails with` modeled panic assertions), `#### Fuzz` (with 1-run endpoint validation), `#### Simulate` (with immutable `let` bindings and deterministic replay), `## Tests`, and `## Expect Failure` on both `## Behavior` negative specimens and `## Tests` suites (never satisfied by solver timeouts, inconclusive results, or runner budget exhaustion).
- **Native test generation:** `generate` compiles ordinary tables and cases into `*_storeypole_test.go`; examples asserting `seed` or `stdout` run under `verify`.
