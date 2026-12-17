# starter-goframe/http Middleware

[English](README.md) | [中文](README_CN.md)

The starter installs no middleware. This example shows the application owning
the chain: request IDs, CORS, and goframe's native panic recovery.

## What it teaches

**1. Middleware is the Driver's.** `group.Middleware(requestID, cors)`
runs for every route in the group; each middleware calls `r.Middleware.Next()`.

**2. Response headers come from the chain.** `X-Request-Id` and
`Access-Control-Allow-Origin` are set before the handler runs.

**3. ghttp recovers panics itself.** A route panic is caught by goframe's native
route-level recovery, answered as a 500 (`exception recovered: boom`), and the
server keeps serving. A hand-written recovery middleware around the route would
not see the panic, so the example deliberately does not add one.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-http.api.addr=127.0.0.1:18082
spring.goframe-http.api.driver=api
spring.goframe-http.api.name=goframe-http-middleware
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
curl -i http://127.0.0.1:18082/hello
curl -i http://127.0.0.1:18082/panic
curl http://127.0.0.1:18082/hello   # still serving
```

## Smoke test

```bash
./check.sh
```

The example self-asserts the headers, the 500 panic path and continued service,
prints `SMOKE OK`, and the script checks the marker plus a graceful SIGTERM
stop. No external service is needed.
