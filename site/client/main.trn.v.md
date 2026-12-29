# site_client/main

Browser WebAssembly controller for `storeypole.westness.cc` (`Only: alloc, dom`), replacing all
inline JavaScript with a single Z3-verified `.wasm` module mounted by `terrane.boot.mjs`.

## Permissions
- Only: `alloc, dom`

## Dependencies
- `std/core` (allow: `pure`)
- `ext/browser` (allow: `alloc, dom`)

## Limits
- Wasm size: <= 64 KB
- Memory: <= 2 MB
- Fuel: <= 2,000,000
- Overflow: checked

## Behavior

### `is_tab_active(tab_id: bytes, active_id: bytes) -> bool`

Returns `true` iff `tab_id` matches `active_id` byte-for-byte.

| tab_id | active_id | returns |
| --- | --- | --- |
| "dispatch" | "dispatch" | true |
| "dispatch" | "stockroom" | false |
| "" | "dispatch" | false |

### `aria_selected_value(active: bool) -> bytes`

Returns `"true"` when `active` is `true`, otherwise `"false"`.

- Returns `len(result) >= 4`

| active | returns |
| --- | --- |
| true | "true" |
| false | "false" |

### `is_copy_ok(status: bytes) -> bool`

Returns `true` iff clipboard write callback status equals `"ok"`.

| status | returns |
| --- | --- |
| "ok" | true |
| "err" | false |
| "" | false |

### `mount() -> unit`

Wires optional `#theme-toggle` via `ext/browser/ux::mount_theme_toggle`, `#copy-install` /
`#install-cmd` clipboard copying with 1600 ms `"copied"` visual feedback, and `[data-tab]` /
`[data-panel]` interactive tab switching.

- Unchecked: `browser DOM event listeners, clipboard, and timer host FFI`
