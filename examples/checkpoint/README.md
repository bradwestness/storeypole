# Checkpoint

Save a local snapshot, read it back, or compare a new stream against it. The command stores raw bytes in `checkpoint.data` in its working directory. `save` replaces the snapshot, `show` writes it to stdout, and `check` succeeds when stdin matches it byte for byte. `save` and `check` accept up to 64 KiB of input.

Build from the repository root and run in a temporary workspace.

```sh
workspace=$(mktemp -d)
go build -o "$workspace/checkpoint" ./examples/checkpoint
(
  cd "$workspace"
  printf 'version=1\n' | ./checkpoint save
  ./checkpoint show
  printf 'version=1\n' | ./checkpoint check
)
```

[The snapshot spec](snapshot.go.v.md) drives overwrites and checks against an isolated virtual filesystem. It distinguishes a saved empty snapshot from an absent one and checks exact equality for binary data. The command tests also exercise the real filesystem and check that oversized input is rejected before writing.

```sh
go generate ./examples/checkpoint
go test ./examples/checkpoint
go tool storeypole verify ./examples/checkpoint
```
