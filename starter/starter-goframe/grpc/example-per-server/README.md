# starter-goframe/grpc per-server example

[English](README.md) | [中文](README_CN.md)

This example shows the **per-server** registration shape for the goframe gRPC starter: two
configured instances (`api` on `127.0.0.1:18041`, `admin` on `127.0.0.1:18042`), each
selecting its own named `RegisterFunc` bean through the entry's `register-func` key.
Selection is explicit configuration, not convention — with two named beans and no
`register-func` key, wiring is ambiguous and fails loud.

Each bean registers the standard `grpc_health_v1` service and marks ONLY its own instance tag
as `SERVING`; every other service name is left unknown on that instance.

## RegisterFunc beans

Two `RegisterFunc` beans, each owning one instance's services:

```go
gs.Provide(func() StarterGoFrameGRPC.RegisterFunc {
	return func(_ string, s *StarterGoFrameGRPC.Server) error {
		registerHealth(s, "api")
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterGoFrameGRPC.RegisterFunc {
	return func(_ string, s *StarterGoFrameGRPC.Server) error {
		registerHealth(s, "admin")
		return nil
	}
}).Name("adminRegister").Caller(1)
```

`registerHealth` registers `grpc_health_v1` and calls `SetServingStatus(tag, SERVING)`, so a
client can prove which bean each instance ran: the wrong bean would leave the queried tag
unstatused.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the goframe servers own their ports.
spring.http.server.enabled=false

# Two instances with distinct goframe names, each selecting its own
# RegisterFunc bean by name.
spring.goframe-grpc.api.addr=127.0.0.1:18041
spring.goframe-grpc.api.name=goframe-grpc-ps-api
spring.goframe-grpc.api.register-func=apiRegister

spring.goframe-grpc.admin.addr=127.0.0.1:18042
spring.goframe-grpc.admin.name=goframe-grpc-ps-admin
spring.goframe-grpc.admin.register-func=adminRegister
```

## Running

```bash
./check.sh
```

`check.sh` builds and runs the example; the self-test calls `grpc_health_v1` `Check` on both
addresses and exits non-zero unless each reports `SERVING` for its own tag. Exit code 0 means
pass.

Manual verification:

```bash
go run . -manual
# grpc_health_probe -addr=127.0.0.1:18041 -service=api
```

## Contrast with the dispatch example

The sibling dispatch shape uses ONE `RegisterFunc` bean that switches on the `name` it is
handed, so neither entry needs a `register-func` key. This example instead keeps one bean per
instance and selects it explicitly.
