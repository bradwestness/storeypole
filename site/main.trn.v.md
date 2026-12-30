# site/main

Pure-Terrane static site builder CLI for `storeypole.westness.cc`.
Renders `index.html` from compile-time verified Tarmac `site/views/*.trn.html` templates,
audits all internal links and `#anchor` fragments via `ext/slipform/site_index::ssg_check_links`,
writes `terrane.boot.mjs` from `ext/browser/bridge::boot_module_js()`, copies static
assets (`style.css`, `CNAME`, and `assets/*`) into the target output directory, and supports
`--serve [--port <N>]` zero-Node live-reload preview via `ext/slipform/serve::slipform_serve`.

## Permissions
- Only: `alloc, async, clock, io, fs, net, rng`

## Dependencies
- `std` (allow: `alloc, async, clock, io, fs, net, rng`)
- `ext/slipform` (allow: `alloc, async, clock, io, fs, net, rng`)
- `ext/browser` (allow: `alloc`)

## Limits
- Wasm size: <= 768 KB
- Memory: <= 16 MB
- Fuel: <= 200,000,000
- Overflow: checked

## Behavior

### `join_path(dir: bytes, rel: bytes) -> bytes`

Joins a base directory path `dir` and relative path `rel` with a single `/` separator when
`dir` is non-empty and does not already end with `/`.

- Returns `len(result) >= 0`

| dir | rel | returns |
| --- | --- | --- |
| "site-dist" | "index.html" | "site-dist/index.html" |
| "site-dist/" | "style.css" | "site-dist/style.css" |
| "" | "CNAME" | "CNAME" |

### `main(args: string) -> int`

Runs the static site build targeting relative output directory `args` (defaulting to
`"site-dist"` when omitted), auditing internal links and `#anchor` targets and returning `1`
if any are broken. Pass `--serve` (with optional `--port <N>`, default `8080`) to build the
site and launch Slipform's live-reload preview server on `127.0.0.1:<port>`. Returns `0` on
success or `1` on error.

- Returns `result == 0 or result == 1`
