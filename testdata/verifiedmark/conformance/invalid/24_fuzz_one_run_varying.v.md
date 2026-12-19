# One run cannot exercise both endpoints

## Behavior

### `within_limit(value: i64) -> bool`

- Returns `result == (value <= 7)`

#### Fuzz (1 runs, `value`: int(6..=8))

- `within_limit(value) == (value <= 7)`
