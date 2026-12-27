# Sorting/BoundedSpec

Exercises VerifiedMark Core v0.5 `- Unchecked: \`<reason>\``, `exists`, `count`, `permutation`, and balanced `bool` examples.

## Permissions
- Only: `pure`

## Limits
- Overflow: checked

## Behavior

### `is_positive(x: int) -> bool`

Balanced `bool` example-only specification covering both `true` and `false`.

| x | returns |
| --- | --- |
| 1 | true |
| 0 | false |
| -5 | false |

### `has_zero(xs: bytes) -> bool`

Demonstrates `exists` and `count` contract primitives.

- Returns `result == exists(i, 0, len(xs), load_u8(xs, i) == 0)`
- Returns `(count(i, 0, len(xs), load_u8(xs, i) == 0) > 0) == result`

### `sort_in_place(xs: bytes) -> bytes`

Demonstrates `permutation(a, b)` alongside `forall`.

- Returns `permutation(result, xs)`
- Returns `forall(i, 0, len(result) - 1, load_u8(result, i) <= load_u8(result, i + 1))`

### `legacy_ffi_shim(code: int) -> int`

Explicitly opted out of contracts while awaiting migration.

- Unchecked: `legacy FFI bridge awaiting specification`
