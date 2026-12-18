# Outyet

Outyet watches an upstream release URL and serves its status at `/`. This Storeypole case study is based on the Go team's Outyet example. [Go example repository](https://go.googlesource.com/example/+/HEAD/outyet/)

[`observe.go.v.md`](observe.go.v.md) defines the publication decision. A `200` confirms the release and stops polling. Other status codes and transport errors leave it pending. The background poller sends `HEAD` requests to the configured URL and retries on the next tick. The HTTP handler reads the current status while the poller is active.

## Run from the Storeypole root

```sh
go run ./examples/outyet -upstream 'https://go.googlesource.com/go/+/refs/tags/go1.24.0'
```

Open `http://127.0.0.1:8080/` or run `curl http://127.0.0.1:8080/`. Use `-listen` to change the address and `-interval` to change the polling interval. An interrupt cancels in-flight probes and shuts down the server.

## Run the tests

```sh
go generate ./examples/outyet
go test -race ./examples/outyet
```

Storeypole generates native tests for the decision table. The hand-written integration tests drive retries with a tick channel, return responses through an in-process `http.RoundTripper`, and read the handler's output through `httptest`. They also check that canceling the poller cancels the upstream request. The tests use no live upstream or wall-clock sleeps.
