# core_v04_runner

Valid Core v0.4 fixture exercising the `proc` capability, `stdin`/`stderr` in inline tables,
`#### Case` struct-field (`returns.<field>`) and post-call `mut`-param (`after <param>.<field>`)
assertions, and extended `#### Scenario` fixtures (`stdin`, `stderr`, `proc`, `fs dir`, and
inbound HTTP server response assertions).

## Permissions
- Only: `alloc, io, fs, proc, http`

## Invariants
- `Breaker`: `0 <= state and state <= 2`

## Behavior

### `greet(args: bytes) -> int`

| args | stdin | returns | stdout | stderr |
| --- | --- | --- | --- | --- |
| "" | "Ada\n" | 0 | "Hello, Ada!\n" | "" |
| "--bad" | "" | 2 | "" | "error: unknown flag\n" |

### `record_failure(breaker: Breaker) -> CheckResult`

#### Case: tripping breaker updates state and returns structured result
- `breaker`: `Breaker { state: 0, failures: 1 }`
- `returns.ok`: `false`
- `returns.code`: `503`
- `after breaker.state`: `1`
- `after breaker.failures`: `2`

### `sync_and_serve(req: bytes) -> bytes`

#### Scenario: runs helper command, checks directory, and serves RSS response
- Given `stdin = "confirm\n"`
- Given `fs dir "assets" exists`
- Given `proc "git" ["status"] -> exit 0 stdout "clean\n" stderr ""`
- Given `http request GET "/feed.xml" headers {"Accept": "application/rss+xml"}`
- When `sync_and_serve("/feed.xml")`
- Then `stderr == ""`
- Then `fs dir "assets" exists`
- Then `proc "git" was called 1 times`
- Then `proc "git" was called 1 times in last call`
- Then `http response status == 200`
- Then `http response header "Content-Type" contains "rss+xml"`
- Then `http response body contains "<rss"`
