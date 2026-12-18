# Draft VerifiedMark Go profile

`verifiedmark-go/0.2` is Storeypole's local draft against `verifiedmark-core/0.2`. The canonical Go profile and full Core conformance remain open.

## Binding and types

Each `<name>.go.v.md` pairs with `<name>.go` in the same Go package. `verify` loads the package for the active Go build configuration, binds each spec entry to a function declared in its paired file, and requires every exported package-level function to have exactly one spec. The title names the specification for readers. The Go declarations determine package identity. Methods, generics, and variadics are outside the checked signature subset.

| Spec type | Go type |
| --- | --- |
| `bool` | `bool` |
| `i32` | `int32` |
| `i64`, `int` | `int64` |
| `error` | The predeclared `error` interface |

Use `(T, error)` for a scalar value plus a trailing error. In contracts, `result` names the first return value and `err` names the trailing error. Both names are in scope only in postconditions. `nil` is the zero interface value. Error contracts model nilness. Equality between two arbitrary non-nil interface values and concrete error identity are unsupported. Use `nil` for error inputs and `nil` or `non_nil` for expected error values. A tuple example puts `error` after `returns`.

## Supported checks

The default permissions are `pure`. `## Permissions` accepts `` - Only: `pure` `` or `` - Only: `alloc` ``. Allocation permission includes creating an error with `errors.New` and a string literal. Calls to local functions with supported bodies are inspected transitively. Unresolved dynamic calls, reflection, cgo, external calls outside the modeled primitive, mutable global access, and unsupported SSA operations produce diagnostics. The analysis starts at the declared entry points. Application adapters outside their call graph can use ordinary Go I/O.

The default arithmetic mode is `checked`. `## Limits` accepts `- Overflow: checked`. The verifier models signed fixed-width Go operations with integer constraints, proving that supported arithmetic and narrowing conversions stay inside the destination range. A direct call to another specified function must establish its `Given` clauses. The verifier inlines bodies for proof and uses no assumed callee postconditions.

`Given`, `Returns`, and `When ..., returns ...` support scalar literals and names, parentheses, unary `not` and `-`, `+`, `-`, `*`, equality, ordering and chained comparisons, `and`, `or`, and `implies`. Boolean and signed integer constants may appear in contracts, tables, and inline `#### Case:` bindings. Unrecognized syntax, unsupported operations, recursion, loops, and exhausted proof budgets stop verification explicitly. `generate` consumes the same declarations and emits native example tests. `verify` checks examples against the lowered implementation and emits `verifiedmark-report/0.2` with a partial-conformance marker.
