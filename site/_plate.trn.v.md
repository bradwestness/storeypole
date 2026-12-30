# site

Pure-Terrane Slipform + Tarmac static site generator for **`storeypole.westness.cc`**.
Compiles `views/*.trn.html` into `index.html`, audits internal links and `#anchor` fragments
with `ext/slipform/site_index::ssg_check_links`, emits `terrane.boot.mjs` from
`ext/browser/bridge::boot_module_js()`, copies static assets (`style.css`, `CNAME`,
and `assets/*`) into `<out_dir>`, and supports `--serve [--port <N>]` zero-Node live-reload
preview via `ext/slipform/serve::slipform_serve`.

## Permissions
- Only: `alloc, async, clock, io, fs, net, rng, dom`

## Dependencies
- `std` (allow: `alloc, async, clock, io, fs, net, rng`)
- `ext/slipform` (allow: `alloc, async, clock, io, fs, net, rng`)
- `ext/browser` (allow: `alloc, dom`)

## Entrypoint
- `main`

## Limits
- Wasm size: <= 768 KB
- Memory: <= 16 MB
- Fuel: <= 200,000,000
- Overflow: checked
