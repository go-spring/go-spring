# starter-kitex Streaming Example

One method in each of the three streaming modes Kitex supports for Thrift — server streaming, client
streaming and bidirectional streaming — over the TTHeaderStreaming protocol. The native stream
middleware is installed through `server.WithStreamOptions` and `client.WithStreamOptions`; Go-Spring
provides the startup and the lifecycle. No registry and no docker; the client connects to `host:port`
directly.

[English](README.md) | [中文](README_CN.md)

## What it teaches

- **Thrift streaming is declared in the IDL, not in the starter.** A method carries the
  `streaming.mode` annotation and the stubs are generated with `kitex -streamx`:

  | Mode | IDL annotation | Server method | Client call |
  | --- | --- | --- | --- |
  | Server streaming `Count` | `(streaming.mode="server")` | `Count(ctx, req, stream)`, `stream.Send` in a loop, returning ends the stream | open, then loop `Recv(ctx)` until `io.EOF` |
  | Client streaming `Sum` | `(streaming.mode="client")` | `Sum(ctx, stream)`, loop `Recv(ctx)`, `SendAndClose` after `io.EOF` | loop `Send(ctx, req)`, then `CloseAndRecv(ctx)` |
  | Bidirectional `Talk` | `(streaming.mode="bidirectional")` | one stream, `Recv(ctx)` and `Send(ctx)` | one stream, `Send(ctx)`, `CloseSend(ctx)`, then `Recv(ctx)` |

  `-streamx` is required for Thrift: the default generator has no Thrift streaming shape and drops
  such methods. The generated client also switches to `transport.TTHeaderStreaming` itself.

- **End of stream is `err == io.EOF`.** Comparing the sentinel directly is what Kitex documents; the
  read that reports `io.EOF` carries no message.

- **Stream middleware is not unary middleware.** A unary middleware wraps one call; a stream
  middleware wraps the stream once, before any message crosses it. Option shape:

  ```go
  server.WithStreamOptions(server.WithStreamMiddleware(serverMW))
  client.WithStreamOptions(client.WithStreamMiddleware(clientMW))
  ```

  The example counts streams (not messages) on both sides and asserts one increment per opened
  stream.

- **Streaming handlers must return for the stream to end.** The example counts handlers still
  running after every client has seen `io.EOF`; the count must be zero, which is the leak check.

- **The Driver is the assembly point.** `streamDriver` is the REPLACE shape: it calls
  `Config.ServerOptions`, appends the native stream option, builds `server.NewServer` and registers
  the generated service. Nothing streaming-specific lives in the starter or in `app.properties`.

- **Readiness needs the port, not the bean graph.** Kitex binds its listener inside `Run`, so the
  self-test waits until `127.0.0.1:8891` accepts a connection before opening a stream. Opening a
  stream against a not-yet-listening server can leave the client stuck.

## Layout

- `idl/stream.thrift`: the `Numbers` service with one method per streaming mode
- `scripts/gen-code.sh`: regenerates `kitex_gen/` with `kitex -streamx`
- `kitex_gen/`: the generated stubs (part of this example, not of the starter)
- `main.go`: the three handlers, the stream middleware, the REPLACE Driver and the self-test
- `conf/app.properties`: the single `spring.kitex.numbers` entry
- `wiring_test.go`, `check.sh`: bean-graph validation and the smoke entry

## Manual Testing

```bash
cd starter/starter-kitex/example-stream
go run . -manual
```

`Numbers` listens on `:8891`. Call it with the generated `numbers` client (see `main.go`); press
`Ctrl+C` to stop.

## Smoke Test

```bash
./check.sh
```

The self-test asserts:

- `Count(5)` delivers `[1 2 3 4 5]` and ends with `io.EOF`
- `Sum(1..10)` answers `55` over `10` messages
- `Talk` echoes `[one two three]` with `speaker="server"` and ends with `io.EOF`
- the server and client stream middlewares each saw exactly 3 streams
- no stream handler is still running after all streams closed

Exit code 0 means pass. No external service is needed.

## Regenerating the Thrift stubs

After editing `idl/stream.thrift`:

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```

## Limits worth knowing

- **Thrift streaming requires `-streamx`.** Without it the generator skips every method carrying
  `streaming.mode` (they are not supported by the default Thrift streaming shape).
- **Shutdown spends the exit window.** With an open TTHeaderStreaming listener, Kitex's native
  `Stop` waits its default 5-second exit window before returning and logs a deadline error; the
  process still exits 0. This is a transport-level wait, not a leaked handler: the self-test
  asserts the handler count is zero before shutdown begins.
