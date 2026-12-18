# checkpoint/snapshot

Save and compare a byte-for-byte checkpoint in the current workspace.

## Permissions
- Only: `fs, alloc`

## Behavior

### `Save(data: bytes) -> error`

Write `checkpoint.data` in the workspace. A later save replaces its contents.

#### Scenario: replace the saved checkpoint
- Given `fs['checkpoint.data'] is absent`
- When `Matches(b"")`
- Then `returns == false`
- When `Save(b"version=one\n")`
- Then `fs['checkpoint.data'] == 'version=one\n'`
- When `Matches(b"version=one\n")`
- Then `returns == true`
- When `Save(b"\xff\0")`
- Then `fs['checkpoint.data'] == b"\xff\0"`
- When `Matches(b"version=one\n")`
- Then `returns == false`
- When `Matches(b"\xff\0")`
- Then `returns == true`

#### Scenario: distinguish an empty snapshot from an absent snapshot
- Given `fs['checkpoint.data'] is absent`
- When `Matches(b"")`
- Then `returns == false`
- When `Save(b"")`
- Then `fs['checkpoint.data'] == b""`
- When `Matches(b"")`
- Then `returns == true`

### `Load() -> (bytes, error)`

- Returns `(err != nil) implies len(result) == 0`

### `Matches(data: bytes) -> bool`

An unavailable checkpoint gives a false result, even when the input is empty.

#### Scenario: a checkpoint is scoped to its virtual workspace
- When `Matches(b"\xff\0")`
- Then `returns == false`

### `EqualBytes(saved: bytes, candidate: bytes) -> bool`

- Returns `result == (saved == candidate)`

| saved | candidate | returns |
| --- | --- | --- |
| b"" | b"" | true |
| b"\xff\0" | b"\xff\0" | true |
| b"\xff\0" | b"\xff" | false |
| b"v1\n" | b"v1" | false |

#### Fuzz (8 runs, `sample`: bytes(0..=64))
- `EqualBytes(sample, sample)`
