# Dispatch

Replay a delivery job's events and calculate its retry schedule. Every job starts queued. The command emits JSON records with the attempt, current state, event time, and retry timestamp when applicable. After a retry is scheduled, the next start advances the replay clock to that timestamp.

Run from the repository root.

```sh
go run ./examples/dispatch -now 100 start retry start retry start deliver
```

The first retry is scheduled at `105`, the second at `120`, and the job reaches `delivered` on attempt three. Use `abandon` to end a queued, running, or waiting job. An invalid transition stops the replay at that event.

- [Workflow spec](workflow.go.v.md) defines the closed-world state diagram and terminal states. Verification exercises every state and event pair.
- [Planner spec](plan.go.v.md) proves the retry timestamp is bounded and uses a declared Go import and topology edge to call the [retry policy](retry/delay.go.v.md). Fuzzing checks the delay cap and monotonicity. The [manifest](_dispatch.go.v.md) supplies a shared capability and instruction ceiling.

```sh
go generate ./examples/dispatch/...
go test ./examples/dispatch/...
go tool storeypole verify ./examples/dispatch/...
```
