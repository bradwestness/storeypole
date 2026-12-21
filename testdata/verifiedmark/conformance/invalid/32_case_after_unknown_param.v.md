# bad_case_after_unknown_param

Invalid Core v0.4 fixture: `#### Case` `after` assertion references an undeclared parameter.

## Permissions
- Only: `pure`

## Behavior

### `bump(counter: Counter) -> int`

#### Case: unknown parameter in after binding
- `counter`: `Counter { n: 0 }`
- `after ghost.n`: `1`
- `returns`: `1`
