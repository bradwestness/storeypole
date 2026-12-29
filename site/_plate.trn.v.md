# site

Pure-Terrane Slipform + Tarmac static site generator for **`storeypole.westness.cc`**.
Compiles `views/*.trn.html` into `index.html`, emits `terrane.boot.mjs` from
`ext/browser/bridge::boot_module_js()`, and copies static assets (`style.css`, `CNAME`,
and `assets/*`) into `<out_dir>`.

## Permissions
- Only: `alloc, io, fs, dom`

## Dependencies
- `std` (allow: `alloc, io, fs`)
- `ext/browser` (allow: `alloc, dom`)

## Entrypoint
- `main`

## Limits
- Wasm size: <= 512 KB
- Memory: <= 16 MB
- Fuel: <= 200,000,000
- Overflow: checked
