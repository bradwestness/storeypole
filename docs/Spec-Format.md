# Spec format

Pair `<name>.go.v.md` with `<name>.go` in the same Go package. Under `## Behavior` declare each exported function with its parameter types and return type. The Go type checker verifies the binding against the active build configuration.

```markdown
# release

## Permissions
- Only: `pure`

## Behavior

### `Observe(published: bool, status: i32) -> bool`

- Returns `result == (published or status == 200)`

| published | status | returns |
| --- | --- | --- |
| false | 404 | false |
| false | 200 | true |
| true | 404 | true |
```

`generate` turns the examples into Go tests. `verify` checks paired Go files and their reachable calls and sends supported proof obligations to Z3. The [draft Go profile](https://github.com/bradwestness/storeypole/blob/main/profiles/go.md) defines the accepted types, permissions, and expressions.
