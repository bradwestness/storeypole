# Bad/UnbalancedBool

## Permissions
- Only: `pure`

## Behavior

### `verify_sig(msg: bytes, sig: bytes) -> bool`

Only checks `true`; a constant-`true` stub would pass!

| msg | sig | returns |
| --- | --- | --- |
| "hello" | "sig" | true |
