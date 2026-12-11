# starter-go-zero/rest Example

[English](README.md) | [中文](README_CN.md)

Two configured instances of one go-zero REST server, both assembled through the `Driver` bean their
`driver` key names. The starter mounts nothing, so the Driver owns the routes. The app self-asserts
both instances and exits non-zero on failure.

## What it shows

**1. The Driver is an injected bean.** Its constructor takes the handler bean, so the routes render
the injected `Greeter` rather than a package global:

```go
gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} })
gs.Provide(func(g *Greeter) StarterGoZeroREST.Driver {
	return apiDriver{greeter: g}
}).Name("apiDriver")
```

**2. Two instances, one Driver.** Each entry is its own key set, its own port and its own server
bean. The `driver` key selects the bean; `name` overrides the `go-zero` default; `addr` is the only
required key:

```properties
spring.go-zero-rest.api.driver=apiDriver
spring.go-zero-rest.api.addr=0.0.0.0:8888
spring.go-zero-rest.api.name=greet

spring.go-zero-rest.admin.driver=apiDriver
spring.go-zero-rest.admin.addr=0.0.0.0:8889
spring.go-zero-rest.admin.name=greet-admin
```

**3. go-zero's own response helpers.** `httpx.OkJson` writes the success body. `httpx.ErrorCtx`
runs the process-wide error renderer installed with `httpx.SetErrorHandler`, which turns a typed
business error into its own status and JSON body:

```go
httpx.SetErrorHandler(func(err error) (int, any) {
	var be *bizError
	if errors.As(err, &be) {
		return be.code, map[string]any{"code": be.code, "message": be.message}
	}
	return http.StatusInternalServerError, map[string]string{"message": err.Error()}
})
```

**4. Graceful stop.** `check.sh` runs the binary in manual mode, sends `SIGTERM`, and requires the
process to exit 0 with the listener closed. Go-Spring's `Stop` runs go-zero's process-wide shutdown
phase, so every go-zero server in the process closes its listener and drains.

## Routes

| Instance | Addr | Route | Result |
| --- | --- | --- | --- |
| `api` | `127.0.0.1:8888` | `GET /greet?name=world` | `{"message":"Hi, world"}` |
| `api` | `127.0.0.1:8888` | `GET /fail` | HTTP 418, `{"code":418,"message":"greeting refused"}` |
| `admin` | `127.0.0.1:8889` | `GET /greet?name=admin` | `{"message":"Hi, admin"}` |

## Manual testing

Terminal 1, start both instances and keep them running:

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
curl 'http://127.0.0.1:8889/greet?name=admin'
# -> {"message":"Hi, admin"}
```

Press `Ctrl+C` to stop.

## Smoke test

```bash
./check.sh
```

`check.sh` builds the example, runs it (the app asserts both instances), then repeats the process
in manual mode to assert a graceful `SIGTERM` stop. Exit code 0 means pass; no external service is
needed.
