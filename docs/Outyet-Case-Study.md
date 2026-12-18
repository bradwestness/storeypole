# Outyet case study

Outyet checks a release URL in a background goroutine and serves the result with `net/http`. Its [publication spec](https://github.com/bradwestness/storeypole/blob/main/examples/outyet/observe.go.v.md) says that an HTTP 200 confirms publication and that a confirmed release stays published.

```sh
go run ./examples/outyet -upstream 'https://go.googlesource.com/go/+/refs/tags/go1.24.0'
```

Open `http://127.0.0.1:8080/` to see the status. The example's integration tests use a fake upstream and explicit ticks to exercise retry and cancellation. See the [example directory](https://github.com/bradwestness/storeypole/tree/main/examples/outyet) for the app and its tests.
