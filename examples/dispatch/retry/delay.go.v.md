# dispatch_retry

Choose a bounded retry delay in seconds. Attempts start at one, and the schedule caps at one minute.

## Permissions
- Only: `pure`

## Limits
- Instructions: 20

## Behavior

### `Delay(attempt: i64) -> i64`

- Returns `result == (if attempt <= 1 then 5 else if attempt == 2 then 15 else if attempt == 3 then 30 else 60)`

| attempt | returns |
| --- | --- |
| 0 | 5 |
| 1 | 5 |
| 2 | 15 |
| 3 | 30 |
| 4 | 60 |
| 9223372036854775807 | 60 |

#### Fuzz (12 runs, `number`: int(0..=100))
- `5 <= Delay(number) <= 60`
- `Delay(number) <= Delay(number + 1)`
