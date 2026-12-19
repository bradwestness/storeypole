# Scenario HTTP count must be a non-negative integer

## Permissions
- Allow: `http`

## Behavior

### `ping() -> bool`

- Returns `result == true`

#### Scenario: Invalid negative request count
- Given `http GET "https://api.example/ping" -> 200 'ok'`
- When `ping()`
- Then `http GET "https://api.example/ping" was called -1 times`
