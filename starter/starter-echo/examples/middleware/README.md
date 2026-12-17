# starter-echo Example

[English](README.md) | [中文](README_CN.md)

One instance whose `Driver` mounts a middleware chain the application wrote itself:
recovery, request ID, access log and CORS. The starter ships no middleware — recovery
included — so every cross-cutting behavior is the application's job, and this example is
what that job looks like on Echo.

## Verification

`check.sh` runs the example in-process: one server built from `spring.echo.api`, a
`Driver` bean that mounts the chain and two routes, and a client that walks them. The
assertions cover a generated and an echoed request ID, a 500 JSON answer to a panicking
handler with the process still serving afterwards, a CORS preflight answered by the policy,
and the access log; the script then confirms the listener was released.

## Features

- **Recovery**: Echo does not recover a panicking handler (`net/http` recovers it per
  connection and closes it), so the application's `recovery` middleware turns the panic into an
  error and answers it through `HTTPErrorHandler` as `500 {"error":"Internal Server Error"}`
- **Request ID**: `requestID` echoes a supplied `X-Request-ID` and generates a random 128-bit
  one when the request carries none; the response always carries it
- **Access log**: `accessLog` writes one line per request — method, path, status, duration —
  and sits outside recovery so a request that ends in a panic is still logged with its final
  status
- **CORS**: a group-level middleware answers the `OPTIONS` preflight on `/api` with
  `204`, `Access-Control-Allow-Origin: *` and `X-Request-ID` allowed
- **Order matters**: `e.Use(requestID, accessLog, recovery)` — the ID is assigned first so
  the log can name the request, and the log wraps recovery

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.echo.api.addr=127.0.0.1:8022
spring.echo.api.driver=api
```

There is no middleware key: the chain is code, mounted by the `Driver` bean.

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-echo/examples/middleware
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i 'http://127.0.0.1:8022/api/greet?name=world'
# -> X-Request-ID: <generated>, {"message":"Hi, world","request_id":"<the same id>"}

curl -i -H 'X-Request-ID: req-7' http://127.0.0.1:8022/api/greet
# -> X-Request-ID: req-7

curl -i http://127.0.0.1:8022/api/panic
# -> 500 {"error":"Internal Server Error"}

curl -i -X OPTIONS -H 'Origin: https://example.com' \
  -H 'Access-Control-Request-Method: GET' http://127.0.0.1:8022/api/greet
# -> 204, Access-Control-Allow-Origin: *
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 8022 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
