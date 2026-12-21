# bad_scenario_http_status

Invalid Core v0.4 fixture: `http response status` outside `100..=599` must be rejected at parse.

## Permissions
- Only: `alloc, http`

## Behavior

### `handle(target: bytes) -> bytes`

#### Scenario: out of range HTTP status
- When `handle("/")`
- Then `http response status == 999`
