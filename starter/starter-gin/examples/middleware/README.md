# starter-gin Example

One instance with the application's own middleware chain. **The starter ships no middleware —
recovery included**, because it builds the engine with `gin.New`: the `Driver` adds them.
Four are hand-written here so the example has no extra dependency: recovery, a request ID and the
access log on the engine, CORS on the `/api` group only.

## Verification

`check.sh` runs the example in-process and the example asserts each middleware from the outside:
the request ID the caller sent comes back and a missing one is generated, a panicking handler
answers 500 and leaves the server serving, the CORS headers are on `/api` responses, and the
preflight is answered with 204. `check.sh` requires the `SMOKE OK` marker, then requires the
access-log line for the recovered panic and confirms the listener was released.

## Features

- **Recovery**: a handler that panics answers `500 {"error":"internal server error"}`; the process
  stays up
- **Request ID**: an incoming `X-Request-ID` is kept and echoed back; without one an ID is
  generated, so every response carries one
- **Access log**: one stdout line per request — method, path, status, duration — including the 500
  a recovered panic produced
- **CORS**: `Access-Control-Allow-Origin: *` on the `/api` group; the preflight is answered with
  204 and names `GET` and `X-Request-ID` as allowed

## Middleware order

Engine-level middleware runs for every route; group-level middleware only for the group's. The
order within a chain matters:

```go
e.Use(accessLog(os.Stdout), recovery())          // engine: every route
api := e.Group("/api", requestID(), cors())      // group: /api only
```

The access log is deliberately **outside** recovery. A panic unwinds the call stack and skips every
middleware's code after its `c.Next()` call, so a logger placed inside `recovery` never writes its
line for a request that panicked. With recovery inside the logger, the panic becomes a 500 response
(`c.AbortWithStatusJSON`), the chain returns normally, and the log records that 500.

The gin idioms on show: a middleware is a `gin.HandlerFunc` that calls `c.Next()` to run the rest of
the chain; `c.AbortWithStatusJSON` (recovery) and `c.AbortWithStatus` (preflight) end the chain with
a response; `c.Use` on the engine and `e.Group(path, ...)` attach at the two scopes.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.gin.api.addr=127.0.0.1:8031
spring.gin.api.driver=api
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-gin/examples/middleware
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i -H 'X-Request-ID: req-123' 'http://127.0.0.1:8031/api/greet?name=world'
# -> 200, X-Request-ID: req-123, {"message":"Hi, world"}

curl -i http://127.0.0.1:8031/api/panic
# -> 500, {"error":"internal server error"}

curl -i -X OPTIONS -H 'Origin: http://localhost:3000' \
  -H 'Access-Control-Request-Method: GET' -H 'Access-Control-Request-Headers: X-Request-ID' \
  http://127.0.0.1:8031/api/greet
# -> 204, Access-Control-Allow-Origin: *
```

Terminal 1 also prints one `access ...` line per request.

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker and the access-log line, then verifies that port 8031 no longer accepts connections after
the graceful exit. Exit code 0 means pass. No external service is needed.
