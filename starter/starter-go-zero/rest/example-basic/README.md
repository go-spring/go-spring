# starter-go-zero/rest Example

[English](README.md) | [中文](README_CN.md)

One go-zero REST server, mounted through the application's `RegisterFunc`. The
starter mounts nothing, so the RegisterFunc owns the routes. The app
self-asserts with a real HTTP client and exits non-zero on failure.

## What it shows

**1. The RegisterFunc is an injected bean.** Its constructor takes the handler
bean, so the routes render the injected `Greeter` rather than a package global:

```go
gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} })
gs.Provide(func(g *Greeter) StarterGoZeroREST.RegisterFunc {
	return func(s *rest.Server) error {
		routes(s, g)
		return nil
	}
})
```

**2. One server, two keys.** `addr` is the only required key; `name` overrides
the `go-zero` default:

```properties
spring.go-zero-rest.addr=0.0.0.0:8888
spring.go-zero-rest.name=greet
```

**3. go-zero's own response helpers.** `httpx.OkJson` writes the success body.
`httpx.ErrorCtx` runs the process-wide error renderer installed with
`httpx.SetErrorHandler`, which turns a typed business error into its own status
and JSON body:

```go
httpx.SetErrorHandler(func(err error) (int, any) {
	var be *bizError
	if errors.As(err, &be) {
		return be.code, map[string]any{"code": be.code, "message": be.message}
	}
	return http.StatusInternalServerError, map[string]string{"message": err.Error()}
})
```

**4. Graceful stop.** `check.sh` runs the binary in manual mode, sends
`SIGTERM`, and requires the process to exit 0 with the listener closed.
Go-Spring's `Stop` runs go-zero's process-wide shutdown phase, so every go-zero
server in the process closes its listener and drains.

## Routes

| Addr | Route | Result |
| --- | --- | --- |
| `127.0.0.1:8888` | `GET /greet?name=world` | `{"message":"Hi, world"}` |
| `127.0.0.1:8888` | `GET /fail` | HTTP 418, `{"code":418,"message":"greeting refused"}` |

## Manual testing

Terminal 1:

```bash
cd starter/starter-go-zero/rest/example-basic
go run . -manual
```

Terminal 2:

```bash
curl 'http://127.0.0.1:8888/greet?name=world'
# -> {"message":"Hi, world"}
curl -i 'http://127.0.0.1:8888/fail'
# -> HTTP/1.1 418 ... {"code":418,"message":"greeting refused"}
```

Press `Ctrl+C` to stop.

## Smoke test

```bash
./check.sh
```

`check.sh` builds the example, runs it (the app asserts the server), then
repeats the process in manual mode to assert a graceful `SIGTERM` stop. Exit
code 0 means pass; no external service is needed.
