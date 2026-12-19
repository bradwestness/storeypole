# One run cannot cover a varying buffer generator

## Constants

- `MAX = 9`

## Behavior

### `count(values: buf) -> i64`

- Returns `result == len(values)`

#### Fuzz (1 runs, `values`: buf(1..=1, 7..=MAX))

- `count(values) == len(values)`
