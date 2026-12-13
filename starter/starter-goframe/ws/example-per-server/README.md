# starter-goframe/ws per-server example

[English](README.md) | [中文](README_CN.md)

This example shows the **per-server** registration shape for the goframe WebSocket starter:
two configured instances (`api` on `127.0.0.1:18021`, `admin` on `127.0.0.1:18022`), each
selecting its own named `RegisterFunc` bean through the entry's `register-func` key.
Selection is explicit configuration, not convention — with two named beans and no
`register-func` key, wiring is ambiguous and fails loud.

On connect each handler writes its instance tag, so the client can prove which bean served
it. The goframe instance is keyed by its configured `name`, hence the distinct names below.

## RegisterFunc beans

Two `RegisterFunc` beans, each owning one instance's route:

```go
gs.Provide(func() StarterGoFrameWS.RegisterFunc {
	return func(_ string, s *StarterGoFrameWS.Server) error {
		s.WS().BindHandler("/tag", tagHandler("api"))
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterGoFrameWS.RegisterFunc {
	return func(_ string, s *StarterGoFrameWS.Server) error {
		s.WS().BindHandler("/tag", tagHandler("admin"))
		return nil
	}
}).Name("adminRegister").Caller(1)
```

`tagHandler` upgrades the request to WebSocket and sends the tag once, which is how the
self-test proves the right bean was selected.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the goframe servers own their ports.
spring.http.server.enabled=false

# Two instances with distinct goframe names (g.Server keys the instance by
# name), each selecting its own RegisterFunc bean by name.
spring.goframe-ws.api.addr=127.0.0.1:18021
spring.goframe-ws.api.name=goframe-ws-ps-api
spring.goframe-ws.api.register-func=apiRegister

spring.goframe-ws.admin.addr=127.0.0.1:18022
spring.goframe-ws.admin.name=goframe-ws-ps-admin
spring.goframe-ws.admin.register-func=adminRegister
```

## Running

```bash
./check.sh
```

`check.sh` builds and runs the example; the self-test connects to both `ws://.../tag`
endpoints and exits non-zero unless each sends its own tag. Exit code 0 means pass.

Manual verification:

```bash
go run . -manual
# websocat ws://127.0.0.1:18021/tag ; websocat ws://127.0.0.1:18022/tag
```

## Contrast with the dispatch example

The sibling dispatch shape uses ONE `RegisterFunc` bean that switches on the `name` it is
handed, so neither entry needs a `register-func` key. This example instead keeps one bean per
instance and selects it explicitly.
