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

- When `amount <= ZERO or refunded < ZERO or refunded > captured`, returns `not result`
- When `amount > ZERO and ZERO <= refunded <= captured`, returns `result == (amount <= captured - refunded)`

| amount | captured | refunded | returns |
| --- | --- | --- | --- |
| 500 | 1000 | 500 | true |
| 501 | 1000 | 500 | false |
| ZERO | 1000 | ZERO | false |
| 1 | 1000 | 1001 | false |
| 1 | 1000 | -1 | false |
