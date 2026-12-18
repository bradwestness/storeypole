# outyet/release

Tracks whether a release has been seen at its upstream URL.

## Permissions
- Only: `pure`

## Behavior

### `Observe(published: bool, status: i32) -> bool`

HTTP 200 confirms publication. Other statuses leave the previous decision in place. Once confirmed, publication remains true.

- Returns `result == (published or status == 200)`

| published | status | returns |
| --- | --- | --- |
| false | 404 | false |
| false | 503 | false |
| false | 302 | false |
| false | 204 | false |
| false | 200 | true |
| true | 404 | true |
| true | 503 | true |

#### Case: repeated confirmation
- `published`: `true`
- `status`: `200`
- `returns`: `true`

#### Scenario: publication survives subsequent errors
- When `Observe(false, 200)`
- Then `returns == true`
- When `Observe(true, 503)`
- Then `returns == true`
