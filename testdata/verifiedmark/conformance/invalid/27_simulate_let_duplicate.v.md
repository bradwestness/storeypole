# Simulate let must not rebind a name

## Behavior

### `roll() -> i64`

- Returns `result >= 0`

#### Simulate (4 seeds, seed_start: 1)
- `let value = roll()`
- `let value = roll()`
- `value >= 0`
