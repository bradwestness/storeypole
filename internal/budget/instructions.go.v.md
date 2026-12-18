# budget/instructions

Checks whether a child instruction budget fits within its parent's budget.

## Permissions
- Only: `pure`

## Behavior

### `Narrows(child: i64, parent: i64) -> bool`

A zero parent represents the absence of a ceiling. With a ceiling, a child needs a positive limit at or below it. Declared instruction limits are validated separately before comparison.

- Returns `result == (parent == 0 or (0 < child and child <= parent))`

| child | parent | returns |
| --- | --- | --- |
| 0 | 0 | true |
| 20 | 0 | true |
| 0 | 20 | false |
| -1 | 20 | false |
| 10 | 20 | true |
| 20 | 20 | true |
| 21 | 20 | false |
| 9223372036854775807 | 9223372036854775807 | true |
