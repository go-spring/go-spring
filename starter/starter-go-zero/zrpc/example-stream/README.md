# starter-go-zero/zrpc Streaming Example

[English](README.md) | [中文](README_CN.md)

One hand-written `grpc.ServiceDesc` carrying a server-streaming method and a client-streaming
method, registered through a REPLACE `Driver`. The client calls `grpc.ClientConn.NewStream`
directly — no generated stubs — and the app asserts the ordered replies and the clean end of both
streams.

## What it shows

**1. Streams live in `grpc.ServiceDesc.Streams`.** Each `grpc.StreamDesc` names the method and says
which directions carry messages; the client passes a matching desc to `NewStream`.

```go
var numbersServiceDesc = grpc.ServiceDesc{
	ServiceName: "example.v1.Numbers",
	HandlerType: (*numbersServer)(nil),
	Streams: []grpc.StreamDesc{
		{StreamName: "Count", Handler: countHandler, ServerStreams: true},
		{StreamName: "Sum", Handler: sumHandler, ClientStreams: true},
	},
}
```

| Mode | Method | Server | Client |
| --- | --- | --- | --- |
| Server streaming | `/example.v1.Numbers/Count` | `RecvMsg` the one request, loop `SendMsg`, return ends the stream | `SendMsg`, `CloseSend`, loop `RecvMsg` until `io.EOF` |
| Client streaming | `/example.v1.Numbers/Sum` | loop `RecvMsg` until `io.EOF`, then one `SendMsg` | loop `SendMsg`, `CloseSend`, `RecvMsg` the answer |

**2. The server sees a `*grpc.ServerStream`.** A stream handler receives the stream, not a decoded
request: a server-streaming handler decodes its single request with `RecvMsg` first (see
`countHandler`), while a client-streaming handler hands the stream over and lets the service read it.

**3. The raw client.** No stub, no reflection: `conn.NewStream(ctx, &grpc.StreamDesc{...}, method)`
returns a `grpc.ClientStream` that speaks `SendMsg` / `RecvMsg`.

```go
stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/example.v1.Numbers/Count")
stream.SendMsg(wrapperspb.Int32(5))
stream.CloseSend()
for {
	response := new(wrapperspb.Int32Value)
	err := stream.RecvMsg(response)
	if err == io.EOF { // clean end; plain comparison, not errors.Is
		break
	}
	// ...
}
```

**4. The Driver is the REPLACE shape.** zrpc has no service-registration handle, so the Driver
builds the server with the register callback in hand. `Config.RpcServerConf()` fills only the
address and name; every other native field is the Driver's call:

```go
conf := c.RpcServerConf()
conf.Health = true   // the starter binds only addr, name and driver
conf.Timeout = 2000

svr := zrpc.MustNewServer(conf, func(s *grpc.Server) {
	s.RegisterService(&numbersServiceDesc, &numbersService{})
})
return StarterGoZeroZRPC.NewServer(c, svr), nil
```

Streaming itself needs no `RpcServerConf` field: the middleware and timeout settings above only
touch unary calls.

**5. No protoc step.** The service is declared by hand, the same shape generated code uses, and the
well-known `wrapperspb.Int32Value` message stands in for generated messages. A real project swaps
this for the code `goctl` generates.

## Layout

- `service.go`: the hand-written `grpc.ServiceDesc`, the two stream handlers and the service
- `main.go`: the REPLACE Driver, the raw-client self-test and the retry that waits for the server
- `conf/app.properties`: the one entry the starter binds

## Manual testing

```bash
go run . -manual
```

The server stays up on `127.0.0.1:8081` until `Ctrl+C`. There is no generated stub and no
reflection, so `./check.sh` is the executable client; any gRPC client that knows
`example.v1.Numbers` can call `/example.v1.Numbers/Count` or `/example.v1.Numbers/Sum` instead.

## Smoke test

```bash
./check.sh
```

The app asserts that `Count(5)` delivers `1 2 3 4 5` in order and then closes, and that
`Sum(1..10)` answers `55` followed by a clean `io.EOF`. Exit code 0 means pass; no external service
is needed.
