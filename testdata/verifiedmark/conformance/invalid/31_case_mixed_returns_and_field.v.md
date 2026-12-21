# bad_case_mixed_returns

Invalid Core v0.4 fixture: `#### Case` mixes bare `returns` and field-level `returns.<field>`.

## Permissions
- Only: `pure`

## Behavior

### `make_status(x: int) -> Status`

#### Case: conflicting return assertions
- `x`: `1`
- `returns`: `Status { ok: true }`
- `returns.ok`: `true`
