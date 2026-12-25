# starter-goframe/http Basic

[English](README.md) | [中文](README_CN.md)

One configured goframe HTTP server. The starter owns the endpoint; the
application's `Server` bean owns the routes and the response middleware.

## What it teaches

**1. One entry becomes one server bean.** `spring.goframe-http.api` produces a
bean named `goframe-http.api`, exported as a `gs.Server`, and it is built by
the `Server` bean named after the entry.

**2. The Server is an injected bean.** Its constructor takes the handler
bean, so the routes render the injected `Greeter` instead of a package global:

```go
gs.Provide(func(g *Greeter) StarterGoFrameHTTP.Server { return &apiServer{g} }).Name("api")
```

Inside `Build` the bean calls `NewInstance(config)` and mounts its routes and
middleware on `Instance.HTTP`.

**3. The response envelope is the application's.** `ghttp.MiddlewareHandlerResponse`
wraps a standard controller's result in `{code,message,data}`. The controller is
bound with `group.Bind`: goframe routes each `(ctx, *Req) (*Res, error)` method by
the `g.Meta` tag on its request type — the shape `gf gen ctrl` produces. An explicit
`WriteStatus` keeps its own status and body.

**4. Shutdown drains and releases the port.** `check.sh` also proves a SIGTERM
stop exits zero and closes the listener.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-http.api.addr=127.0.0.1:18080
spring.goframe-http.api.name=goframe-http-basic
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
curl http://127.0.0.1:18080/hello
curl 'http://127.0.0.1:18080/greet?name=Go-Spring'
curl -i http://127.0.0.1:18080/fail
```

## Smoke test

```bash
./check.sh
```

The example self-asserts with a real HTTP client, prints `SMOKE OK`, and the
script then checks the `SMOKE OK` marker plus a graceful SIGTERM stop. Exit code
0 means pass; no external service is needed.
