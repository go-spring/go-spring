# starter-go-zero/rest WebSocket Example

[English](README.md) | [中文](README_CN.md)

One go-zero REST server carrying a **WebSocket** route on the native
`rest.Server`, mounted through the application's `Driver` bean. WebSocket is
the one non-request/response shape go-zero serves on top of `rest.Server`, and
go-zero's `.api` DSL cannot describe it, so everything here is hand-written: the
frame types live in `main.go` and the upgrade loop is the route's handler. The
app self-asserts with a real WebSocket client and exits non-zero on failure.

## What it teaches

**1. A WebSocket route is a route whose handler never returns.** It upgrades
the connection and owns it for the connection's whole lifetime, answering one
frame per frame; `httpx.Parse` / `httpx.OkJsonCtx` play no part once upgraded:

```go
srv.REST().AddRoutes([]rest.Route{
	{Method: http.MethodGet, Path: "/greet", Handler: d.greetWS},
})
```

**2. The upgrade works because go-zero's response writer supports
`http.Hijacker`**, so a WS route is added exactly like a REST route — no
separate server, no separate port.

**3. Per-frame errors do not tear the connection down.** A malformed frame is
answered with `{"error":"bad json"}` and the loop continues; only a read or
write failure (or the client's Close) ends it.

**4. Native configuration stays native.** `conf/api.yaml` is a go-zero config
loaded by `conf.Load`; `spring.go-zero-rest.addr` owns the endpoint. The
per-request `Timeout` does not apply to an upgraded connection.

## Configuration

`conf/app.properties`:

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.driver=api
spring.go-zero-rest.config-file=conf/api.yaml
```

## Manual testing

```bash
cd starter/starter-go-zero/rest/examples/websocket
go run . -manual
```

Then point any WebSocket client at `ws://127.0.0.1:8888/greet` and send
`{"name":"go-zero"}`; the server answers `{"greeting":"Hello, go-zero!"}` on the
same connection, once per frame. `wscat -c ws://127.0.0.1:8888/greet` works.

## Smoke test

```bash
./check.sh
```

The example dials the in-process server, sends one malformed and two good
frames over the same connection, asserts each answer, and prints `SMOKE OK`;
`check.sh` then proves a SIGTERM stop exits zero and releases the port. No
external service is needed.
