# Simulate let must not shadow result

## Behavior

### `roll() -> i64`

- Returns `result >= 0`

#### Simulate (4 seeds, seed_start: 1)
- `let result = roll()`
- `result >= 0`
