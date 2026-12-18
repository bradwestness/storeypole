# specfile

Classifies file basenames during Go specification discovery.

## Permissions
- Only: `pure`

## Behavior

### `IsLeaf(name: string) -> bool`

A leaf specification has the Go specification suffix and starts with neither a dot nor an underscore. The same rule applies to behavior and test specifications.

- Returns `result == (ends_with(name, ".go.v.md") and not starts_with(name, ".") and not starts_with(name, "_"))`

| name | returns |
| --- | --- |
| "refund.go.v.md" | true |
| "refund_test.go.v.md" | true |
| "_package.go.v.md" | false |
| ".hidden.go.v.md" | false |
| ".go.v.md" | false |
| "refund.v.md" | false |
| "refund.go.v.md.bak" | false |

### `IsManifest(name: string) -> bool`

A Go directory manifest starts with an underscore and has the Go specification suffix.

- Returns `result == (starts_with(name, "_") and ends_with(name, ".go.v.md"))`

| name | returns |
| --- | --- |
| "_package.go.v.md" | true |
| "_.go.v.md" | true |
| "package.go.v.md" | false |
| "._package.go.v.md" | false |
| "_package.v.md" | false |
