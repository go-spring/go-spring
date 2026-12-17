# starter-hertz Example

One instance with the application's own middleware chain. **The starter ships no middleware —
recovery included**, because it builds the engine with hertz's `server.New`, which installs
none: the `Driver` adds them.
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
h.Use(accessLog(os.Stdout), recovery())          // engine: every route
api := h.Group("/api", requestID(), cors())      // group: /api only
```

The access log is deliberately **outside** recovery. A panic unwinds the call stack and skips every
middleware's code after its `c.Next(ctx)` call, so a logger placed inside `recovery` never writes
its line for a request that panicked. With recovery inside the logger, the panic becomes a 500
response (`c.Abort()` then `c.JSON`), the chain returns normally, and the log records that 500.

The hertz idioms on show: a middleware is an `app.HandlerFunc` — `func(ctx context.Context, c
*app.RequestContext)` — that calls `c.Next(ctx)` to run the rest of the chain; `c.Abort()` followed
by `c.JSON` (recovery) and `c.AbortWithStatus` (preflight) end the chain with a response; `h.Use`
on the engine and `h.Group(path, ...)` attach at the two scopes.

The engine keeps a last line of defence of its own: whatever escapes the chain is recovered and
handed to its `PanicHandler`, which by default logs the stack and answers a bare 500. A panicking
handler never takes the process down; the middleware adds the JSON contract and the log line.

The hertz-contrib organization publishes ready-made `cors` and `requestid` middlewares. They are
not used here, so the example stays dependency-free and shows what those packages do.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8051
spring.hertz.api.driver=api
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/examples/middleware
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i -H 'X-Request-ID: req-123' 'http://127.0.0.1:8051/api/greet?name=world'
# -> 200, X-Request-ID: req-123, {"message":"Hi, world"}

curl -i http://127.0.0.1:8051/api/panic
# -> 500, {"error":"internal server error"}

curl -i -X OPTIONS -H 'Origin: http://localhost:3000' \
  -H 'Access-Control-Request-Method: GET' -H 'Access-Control-Request-Headers: X-Request-ID' \
  http://127.0.0.1:8051/api/greet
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
marker and the access-log line, then verifies that port 8051 no longer accepts connections after
the graceful exit. Exit code 0 means pass. No external service is needed.
