# site_client

Pure-Terrane, Z3-verified browser WebAssembly controller (`Only: alloc, dom`) powering all
client-side interactivity on **`storeypole.westness.cc`**: theme toggle support
(`ext/browser/ux::mount_theme_toggle`), one-click install command clipboard copy
(`#copy-install` / `#install-cmd`), and comparison tab switching (`[data-tab]` / `[data-panel]`).

Compiled to `wasm/site.wasm` and loaded via `ext/browser/bridge::boot_module_js()`
(`terrane.boot.mjs`) with zero hand-written UI JavaScript.

## Permissions
- Only: `alloc, dom`

## Dependencies
- `std/core` (allow: `pure`)
- `ext/browser` (allow: `alloc, dom`)

## Entrypoint
- `main::mount`

## Limits
- Wasm size: <= 64 KB
- Memory: <= 2 MB
- Fuel: <= 2,000,000
- Overflow: checked
