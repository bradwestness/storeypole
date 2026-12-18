# Stockroom

Replay inventory operations for one bin. The command reads JSON operations from standard input and emits one JSON record per operation with the outcome and current inventory. Rejected quantities leave the inventory unchanged and processing continues. Malformed input or an unknown action stops processing at that operation.

Run from the repository root.

```sh
go run ./examples/stockroom -capacity 10 <<'JSON'
{"action":"receive","quantity":8}
{"action":"reserve","quantity":5}
{"action":"reserve","quantity":4}
{"action":"ship","quantity":3}
{"action":"release","quantity":2}
JSON
```

The second reservation is rejected because only three units are available. The final bin contains five units on hand and no reservations.

[The inventory spec](inventory.go.v.md) proves capacity and reservation invariants on mutable records. Its contracts check when quantities are accepted, exactly which fields change on success, and what happens on rejection. Generated tests exercise individual operations. The command tests exercise a stream of operations and its error handling.

```sh
go generate ./examples/stockroom
go test ./examples/stockroom
go tool storeypole verify ./examples/stockroom
```
