# starter-go-zero/zrpc Example

[English](README.md) | [中文](README_CN.md)

One go-zero zrpc server. The `OptionsFunc` tunes the native `RpcServerConf` and
returns native `grpc.ServerOption` values; the `RegisterFunc` registers the
service. The app self-asserts over real gRPC calls and exits non-zero on
failure.

## What it shows

**1. The two extension points are beans.** The `OptionsFunc` sets the fields
the starter does not bind and contributes a unary interceptor and a server
option; the `RegisterFunc` injects the handler bean and registers the service:

```go
gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
	return func(_ StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
		conf.Health = true   // the starter binds only addr and name
		conf.Timeout = 2000
		return []grpc.ServerOption{
			grpc.ChainUnaryInterceptor(instanceInterceptor("api")),
			grpc.MaxRecvMsgSize(4 << 20),
		}, nil
	}
})
gs.Provide(func(g *Greeter) StarterGoZeroZRPC.RegisterFunc {
	return func(s *grpc.Server) error {
		s.RegisterService(&greeterServiceDesc, &greetingService{greeter: g})
		return nil
	}
})
```

**2. One server, two keys.** `addr` is the only required key; `name` overrides
the `go-zero` default:

```properties
spring.go-zero-zrpc.addr=0.0.0.0:8081
spring.go-zero-zrpc.name=greet-rpc
```

**3. No protoc step.** The example declares its service by hand with
`grpc.ServiceDesc`, the same shape generated code uses, and uses the well-known
`wrapperspb.StringValue` message. A real project swaps this for the code
`goctl` generates.

**4. Business errors are gRPC status codes.** An empty name answers
`codes.InvalidArgument`; the literal `refuse` answers `codes.FailedPrecondition`.
The client asserts both.

**5. Native health.** `conf.Health = true` makes zrpc register
`grpc.health.v1.Health`; the test checks `SERVING`. The starter's mapped conf
leaves `Health` at its zero value, so this is the OptionsFunc's call.

**6. Graceful stop.** `check.sh` runs the binary in manual mode, sends
`SIGTERM`, and requires the process to exit 0 with the listener closed.
Go-Spring's `Stop` runs go-zero's process-wide shutdown phase, which calls
`GracefulStop` on every zrpc server in the process.

## The hand-written service

| Item | Value |
| --- | --- |
| Service name | `example.v1.Greeter` |
| Method | `/example.v1.Greeter/Greet` |
| Request / response | `google.protobuf.StringValue` |
| Success | `"Hi, <name>"` |
| `""` | `codes.InvalidArgument` |
| `"refuse"` | `codes.FailedPrecondition` |

## Manual testing

Terminal 1:

```bash
cd starter/starter-go-zero/zrpc/example-basic
go run . -manual
```

Terminal 2:

```bash
# native health service
grpcurl -plaintext localhost:8081 grpc.health.v1.Health/Check
# -> {"status":"SERVING"}

# the example's service; a real project calls its generated client stub
grpcurl -plaintext -d '{"value":"world"}' localhost:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

Press `Ctrl+C` to stop.

## Smoke test

```bash
./check.sh
```

`check.sh` builds the example, runs it (the app asserts the greeting, the
interceptor header, health and the two error paths), then repeats the process
in manual mode to assert a graceful `SIGTERM` stop. Exit code 0 means pass; no
external service is needed.
