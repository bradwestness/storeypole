# refund

Decides whether a refund fits within the remaining captured balance.

## Permissions
- Only: `pure`

## Limits
- Overflow: checked

## Constants
- `ZERO = 0`

## Behavior

### `CanRefund(amount: i64, captured: i64, refunded: i64) -> bool`

Amounts are in cents. A refund must be positive and fit the unrefunded balance. An invalid balance rejects the refund.

- Returns `result == (if amount <= ZERO or not (refunded between ZERO and captured) then false else amount <= captured - refunded)`

| amount | captured | refunded | returns |
| --- | --- | --- | --- |
| 500 | 1000 | 500 | true |
| 501 | 1000 | 500 | false |
| ZERO | 1000 | ZERO | false |
| 1 | 1000 | 1001 | false |
| 1 | 1000 | -1 | false |

#### Fuzz (10 runs, `amount`: int(-1..=1001))
- `CanRefund(amount, 1000, 0) == (0 < amount <= 1000)`

#### Simulate (2 seeds, seed_start: 100)
- `CanRefund(999, 1000, 1) and not CanRefund(1000, 1000, 1)`
