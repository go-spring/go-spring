# starter-go-zero/zrpc Example

[English](README.md) | [中文](README_CN.md)

Two configured instances of one go-zero zrpc server, both assembled through the `Driver` bean their
`driver` key names. zrpc has no service-registration handle, so the Driver is the REPLACE shape: it
builds the server with its register callback in hand. The app self-asserts both instances over real
gRPC calls and exits non-zero on failure.

## What it shows

**1. The Driver is an injected bean, and it replaces the assembly.** It tunes the native
`RpcServerConf`, builds the server with `zrpc.MustNewServer(conf, register)`, then uses the native
server extension points before the starter starts it:

```go
conf := c.RpcServerConf()
conf.Health = true   // the starter binds only addr, name and driver
conf.Timeout = 2000

svr := zrpc.MustNewServer(conf, func(s *grpc.Server) {
	s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.greeter})
})
svr.AddUnaryInterceptors(instanceInterceptor(name)) // native interceptor
svr.AddOptions(grpc.MaxRecvMsgSize(4 << 20))        // native grpc.ServerOption
return StarterGoZeroZRPC.NewServer(c, svr), nil
```

**2. Two instances, one Driver, told apart by the name.** The unary interceptor stamps the entry's
name into the response header, so the test proves each call reached the instance it dialed:

```properties
spring.go-zero-zrpc.api.driver=apiDriver
spring.go-zero-zrpc.api.addr=0.0.0.0:8081
spring.go-zero-zrpc.api.name=greet-rpc

spring.go-zero-zrpc.admin.driver=apiDriver
spring.go-zero-zrpc.admin.addr=0.0.0.0:8082
spring.go-zero-zrpc.admin.name=greet-rpc-admin
```

**3. No protoc step.** The example declares its service by hand with `grpc.ServiceDesc`, the same
shape generated code uses, and uses the well-known `wrapperspb.StringValue` message. A real project
swaps this for the code `goctl` generates.

**4. Business errors are gRPC status codes.** An empty name answers `codes.InvalidArgument`; the
literal `refuse` answers `codes.FailedPrecondition`. The client asserts both.

**5. Native health.** `conf.Health = true` makes zrpc register `grpc.health.v1.Health`; the test
checks `SERVING`. The starter's mapped conf leaves `Health` at its zero value, so this is the
Driver's call.

**6. Graceful stop.** `check.sh` runs the binary in manual mode, sends `SIGTERM`, and requires the
process to exit 0 with the listener closed. Go-Spring's `Stop` runs go-zero's process-wide shutdown
phase, which calls `GracefulStop` on every zrpc server in the process.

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

Terminal 1, start both instances and keep them running:

```bash
cd starter/starter-go-zero/zrpc/example-basic
go run . -manual
```

Terminal 2:

```bash
# native health service on the api instance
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

`check.sh` builds the example, runs it (the app asserts both instances, health and the two error
paths), then repeats the process in manual mode to assert a graceful `SIGTERM` stop. Exit code 0
means pass; no external service is needed.
