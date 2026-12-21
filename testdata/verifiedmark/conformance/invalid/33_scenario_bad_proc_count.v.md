# bad_scenario_proc_count

Invalid Core v0.4 fixture: `proc` call-count assertion uses a negative count.

## Permissions
- Only: `alloc, proc`

## Behavior

### `run_tool(cmd: bytes) -> int`

#### Scenario: negative proc count rejected at parse
- When `run_tool("echo")`
- Then `proc "echo" was called -1 times`
