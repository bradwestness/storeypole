# dispatch_plan

Calculate a retry timestamp using the dispatch retry policy.

## Permissions
- Only: `pure`

## Limits
- Instructions: 40

## Constants
- `MAX_NOW = 9223372036854775747`

## Imports
- `retry` from `retry/delay.go.v.md`

## Topology
~~~mermaid
flowchart LR
dispatch_plan -->|pure| dispatch_retry
~~~

## Behavior

### `RetryAt(now: i64, attempt: i64) -> i64`

Reject a negative timestamp or a value too close to the integer limit to accommodate the full delay schedule by returning `-1`.

- When `now < 0 or now > MAX_NOW`, returns `result == -1`
- When `0 <= now <= MAX_NOW`, returns `now + 5 <= result <= now + 60`

| now | attempt | returns |
| --- | --- | --- |
| 100 | 1 | 105 |
| 100 | 2 | 115 |
| 100 | 3 | 130 |
| 100 | 4 | 160 |
| -1 | 1 | -1 |
| MAX_NOW | 4 | 9223372036854775807 |
| 9223372036854775807 | 4 | -1 |

#### Scenario: cap a late retry
- When `RetryAt(100, 50)`
- Then `returns == 160`
