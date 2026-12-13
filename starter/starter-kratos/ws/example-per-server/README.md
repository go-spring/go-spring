# starter-kratos/ws per-server example

[English](README.md) | [中文](README_CN.md)

This example shows the **per-server** registration shape for the kratos-transport WebSocket
starter: two configured instances (`api` on `127.0.0.1:18071`, `admin` on
`127.0.0.1:18072`), each selecting its own named `RegisterFunc` bean through the entry's
`register-func` key. Selection is explicit configuration, not convention — with two named
beans and no `register-func` key, wiring is ambiguous and fails loud.

Each bean binds the application-defined tag frame type to a handler that replies with its
instance tag on the same session, so the client can prove which bean each instance ran.

## RegisterFunc beans

Two `RegisterFunc` beans, each owning one instance's handler:

```go
gs.Provide(func() StarterKratosWS.RegisterFunc {
	return func(_ string, s *StarterKratosWS.Server) error {
		registerTag(s.WS(), "api")
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterKratosWS.RegisterFunc {
	return func(_ string, s *StarterKratosWS.Server) error {
		registerTag(s.WS(), "admin")
		return nil
	}
}).Name("adminRegister").Caller(1)
```

`registerTag` binds `tagMessageType` (an application-defined frame discriminator, `1`), and
the handler sends back `map[string]string{"message": tag}`.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos servers own their ports.
spring.http.server.enabled=false

# Two instances with distinct kratos names, each selecting its own RegisterFunc
# bean by name.
spring.kratos-ws.api.addr=127.0.0.1:18071
spring.kratos-ws.api.name=kratos-ws-ps-api
spring.kratos-ws.api.path=/api
spring.kratos-ws.api.register-func=apiRegister

spring.kratos-ws.admin.addr=127.0.0.1:18072
spring.kratos-ws.admin.name=kratos-ws-ps-admin
spring.kratos-ws.admin.path=/admin
spring.kratos-ws.admin.register-func=adminRegister
```

## Running

```bash
./check.sh
```

`check.sh` builds and runs the example; the self-test connects to both `/api` and `/admin`,
sends a framed tag message, and exits non-zero unless each replies with its own tag. Exit
code 0 means pass.

Manual verification:

```bash
go run . -manual
# websocat ws://127.0.0.1:18071/   # send a framed tag message
```

## Contrast with the dispatch example

The sibling dispatch shape uses ONE `RegisterFunc` bean that switches on the `name` it is
handed, so neither entry needs a `register-func` key. This example instead keeps one bean per
instance and selects it explicitly.
