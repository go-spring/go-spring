# starter-kratos/grpc per-server example

[English](README.md) | [中文](README_CN.md)

This example shows the **per-server** registration shape for the kratos gRPC starter: two
configured instances (`api` on `127.0.0.1:18051`, `admin` on `127.0.0.1:18052`), each
selecting its own named `RegisterFunc` bean through the entry's `register-func` key.
Selection is explicit configuration, not convention — with two named beans and no
`register-func` key, wiring is ambiguous and fails loud.

Each bean registers a small hand-written (code-gen-free) `ps.Tag` unary service that answers
with its instance tag, so the client can prove which bean each instance ran.

## RegisterFunc beans

Two `RegisterFunc` beans, each owning one instance's service:

```go
gs.Provide(func() StarterKratosGRPC.RegisterFunc {
	return func(_ string, s *StarterKratosGRPC.Server) error {
		s.GRPC().RegisterService(&tagDesc, tagImpl{tag: "api"})
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterKratosGRPC.RegisterFunc {
	return func(_ string, s *StarterKratosGRPC.Server) error {
		s.GRPC().RegisterService(&tagDesc, tagImpl{tag: "admin"})
		return nil
	}
}).Name("adminRegister").Caller(1)
```

`tagDesc` is a hand-written `grpc.ServiceDesc` whose request and response are
`google.protobuf.StringValue`, so the client calls it with the stock proto codec.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos servers own their ports.
spring.http.server.enabled=false

# Two instances with distinct kratos names, each selecting its own RegisterFunc
# bean by name.
spring.kratos-grpc.api.addr=127.0.0.1:18051
spring.kratos-grpc.api.name=kratos-grpc-ps-api
spring.kratos-grpc.api.register-func=apiRegister

spring.kratos-grpc.admin.addr=127.0.0.1:18052
spring.kratos-grpc.admin.name=kratos-grpc-ps-admin
spring.kratos-grpc.admin.register-func=adminRegister
```

## Running

```bash
./check.sh
```

`check.sh` builds and runs the example; the self-test invokes `ps.Tag/Get` on both addresses
and exits non-zero unless each returns its own tag. Exit code 0 means pass.

Manual verification:

```bash
go run . -manual
# grpcurl -plaintext -d '{}' 127.0.0.1:18051 ps.Tag/Get
```

## Contrast with the dispatch example

The sibling dispatch shape uses ONE `RegisterFunc` bean that switches on the `name` it is
handed, so neither entry needs a `register-func` key. This example instead keeps one bean per
instance and selects it explicitly.
