# Storeypole Go bindings

Storeypole targets the upstream [VerifiedMark Go profile draft](https://github.com/bradwestness/verifiedmark/blob/98a2d6cb3533e0d5b11bcd84c9acdf8a5d0e9291/profiles/go.md), `verifiedmark-go/0.1`, on `verifiedmark-core/0.2`. This page documents Storeypole's supported checks and extensions. See the [conformance matrix](../CONFORMANCE.md) for coverage and gaps.

## Go artifacts

Pair `<name>.go.v.md` with `<name>.go`. `Behavior` binds each declared function to its paired Go file. Each exported package-level function requires one specification. `Interface` declares a spec-only module. `Tests` pairs with a `<name>_test.go` file and declares zero-argument `bool` or `unit` functions. A Boolean test succeeds when it returns true. `Expect Failure` matches the stage and optional message or target substring.

| Spec type | Go type or representation |
| --- | --- |
| `bool` | `bool` |
| `i32` | `int32` |
| `i64`, `int` | `int64` |
| `f64` | `float64` with IEEE-754 semantics |
| `string`, `bytes` | `string` or `[]byte` with byte-indexed semantics |
| `unit` | No return values |
| `error` | Predeclared `error` interface with nilness checks |
| Exported named enum | Defined signed integer type with distinct named constants |
| Exported named record | Defined Go struct with supported scalar and nested record fields |

Use `(T, error)` for a scalar or record plus a trailing error. In postconditions, `result` names the first return value and `err` names the trailing error. An error example uses `nil` or `non_nil`. A typed nil pointer boxed as an error is `non_nil`. A record returned with an error must satisfy its invariants on success. A parameter such as `c: mut Counter` binds a non-nil `*Counter` and makes `old(c.Field)` available in postconditions. The verifier checks aliasing among mutable parameters. Counterexamples report aliases when they affect the result.

## Policies and dependencies

A Go module can define one `_*.go.v.md` directory manifest per directory. Descendants inherit `Permissions`, `Limits`, and `Bindings`. Permission sets can narrow. An explicit inherited overflow mode carries through descendants. An instruction budget may tighten.

`checked` proves fixed-width arithmetic safety. `bv` uses Go's signed two's-complement arithmetic. `unbounded` verifies integer contracts over mathematical integers and executes concrete examples with Go machine arithmetic. Checked and bit-vector modes support signed shifts and bitwise operators. All supported integer division requires nonzero divisors. Storeypole's `Instructions` extension limits the conservative SSA instruction bound established by symbolic execution.

`Imports` resolves workspace-confined paths. Linked Go calls use the declared Go dependency or the concrete module selected by an interface binding. The verifier checks permission attenuation, overflow compatibility, and callee preconditions before proving the caller. `Implements` and `Bindings` overlay module-level interface contracts and invariants. Foreign imports require a passing, matching `.verified.json` attestation for the tagged Rust, .NET, or WebAssembly profile.

## Contracts and executable checks

Contracts support guarded Boolean expressions, scalar arithmetic and comparisons, member access, enum `is` and `tag`, `old`, `forall`, and `load_u8`. Strings and buffers support length, emptiness, exact matching, prefix, suffix, containment, and ASCII character predicates. Report witnesses encode non-UTF-8 strings with a `base64` value.

`verify` executes tables, named cases, host scenarios, Mermaid sequences, enum state machines, fuzz properties, native test specifications, and multi-seed simulations from the paired Go SSA. String and byte fixtures resolve `@file("relative/path")` within the specification directory. A fenced case preserves whitespace and uses LF line endings between lines. `generate` emits native Go tests for ordinary tables and cases. Tables with seed or stdout assertions run through `verify`.

The state machine profile represents transitions as `step(State, Event) -> (State, error)` with nil errors for accepted moves. It checks the entire Cartesian product of the declared state and event constants. Fuzzing tests both endpoints of every declared range. A single requested seed executes both endpoint cases. Simulations reset the virtual host for each seed and compare the first seed's replay with its original return values, stdout, and executed SSA instruction count.

| Capability | Modeled Go operations |
| --- | --- |
| `alloc` | `errors.New` with literal text, selected string and byte conversions, and supported host operations that allocate |
| `clock` | `time.Now().Unix()` against the virtual clock |
| `rng` | `math/rand/v2.Int64` and `Int64N` against the run's seeded generator |
| `io` | `os.Stdout.WriteString` against captured virtual stdout |
| `fs` | `os.OpenRoot(".")` and modeled `Root.ReadFile`, `WriteFile`, and `Close` against the run's virtual filesystem |
| `http` | `net/http.Get`, `Head`, and `Post` with modeled string bodies, response status, and byte body reads |

The Go verifier rejects constructs outside its proof and host models. [Conformance matrix](../CONFORMANCE.md)
