# starter-echo Example

[English](README.md) | [中文](README_CN.md)

One instance serving an API defined in an IDL. **`idl/greet.idl` is the contract**: the routes,
how parameters bind, the validation rules and the OpenAPI document all come from it. `idl/gen.sh`
runs [`gs-http-gen`](../../../../gs/gs-http-gen) on it and produces framework-agnostic
routers (`greet.Routers`); the application implements the generated `GreetService`, and the small
echo adapter in `main.go` (`mount`) mounts the routers. No handler parses a parameter or checks
a rule by hand.

## Verification

`check.sh` first regenerates `idl/gen` and `idl/openapi.json` and fails if they differ from the
committed files, so the code it runs is what the IDL says. It then runs the example in-process,
and the example asserts the generated routes from the outside: the path and query parameters
arrive bound, a name longer than the IDL allows is rejected with 400 without any handler code, a
valid order is echoed, an out-of-range `count` and a missing `count` are rejected with 400, and
the SSE rpc streams three events by default and five on request. `check.sh` requires the
`SMOKE OK` marker, then confirms the listener was released.

## Features

- **IDL-defined routes**: `GET /greet/{name}`, `POST /orders`, `GET /ticks` (SSE) — three lines of
  IDL each
- **Generated binding**: the path parameter, the `verbose` query and the JSON body are bound by
  the generated code
- **Generated validation**: `len($) <= 32`, `$ > 0 && $ <= ORDER_COUNT_MAX` and the `required`
  fields are enforced before the handler runs
- **Generated OpenAPI**: `idl/openapi.json` (3.0.3) is derived from the same IDL — the document
  `starter-swagger` serves
- **~40 lines of framework-specific code**: `mount` and its `RequestContext` are the only code
  that knows about echo

## How the pieces fit

```go
mount(s.Echo(), greet.Routers(&greetService{}, newRequestContext))
```

`greet.Routers` returns `[]httpsvr.Router` — method, a pathidl pattern (`/greet/{name}`) and a
plain `http.HandlerFunc`. The adapter does two things: it translates the pattern to echo's syntax
(`/greet/:name`) with `pathidl`, and it registers each handler behind a closure that stores the
`echo.Context` on the request so `newRequestContext` can recover it. The generated handler reads
path values through that `httpsvr.RequestContext`, never through echo.

### Errors are the application's call

`httpsvr`'s default error handler answers every failure with 500 and plain text. A request that
does not decode, bind or validate is the caller's mistake, so the example installs an
`httpsvr.ErrorHandler` that answers those with 400 and a JSON body. The errors carry no type —
only the fixed message prefixes `httpsvr` wraps them with — so that is what it matches on. The
message names the Go field (`CreateOrderReq.Count`), not the wire name.

### Two things to know about the generator

- A `const int` becomes an `int64`, which does not compare with `len()`'s `int`. String-length
  limits are written as literals in the IDL for that reason.
- Every rpc needs `contentType` and the three timeout annotations, and a `meta.json` must sit
  next to the `.idl` files; the tool reads both from its working directory.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.echo.api.addr=127.0.0.1:8044
spring.echo.api.driver=api
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-echo/examples/idl
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i http://127.0.0.1:8044/greet/Ada
# -> 200, {"greeting":"Hello, Ada!"}

curl -i 'http://127.0.0.1:8044/greet/Ada?verbose=true'
# -> 200, {"greeting":"Hello, Ada, Ada!"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8044/orders
# -> 200, {"order_id":"ord-book","item":"book","count":2}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8044/orders
# -> 400, {"error":"validate error: validate failed on \"CreateOrderReq\": ..."}

curl -i 'http://127.0.0.1:8044/ticks'
# -> 200, text/event-stream, three events
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 8044 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
