# starter-hertz Example

[English](README.md) | [中文](README_CN.md)

One instance serving an API defined in an IDL. **`idl/greet.idl` is the contract**: the routes,
how parameters bind, the validation rules and the OpenAPI document all come from it. `idl/gen.sh`
runs [`gs-http-gen`](../../../../gs/gs-http-gen) on it and produces framework-agnostic
routers (`greet.Routers`); the application implements the generated `GreetService`, and
`starter-hertz/router` mounts the routers on hertz. No handler parses a parameter or checks a
rule by hand.

## Verification

`check.sh` first regenerates `idl/greet` and `idl/openapi.json` and fails if they differ from the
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
- **One line of framework-specific code**: `router.Mount`, from `go-spring.org/starter-hertz/router`,
  is all the example knows about hertz. It is built on hertz's own `adaptor`, which runs a
  net/http handler inside a hertz handler and streams what it writes to the connection

## How the pieces fit

```go
routers := greet.Routers(&greetService{}, router.NewRequestContext)
router.Mount(s.Hertz, routers)
```

`greet.Routers` returns `[]httpsvr.Router` — method, a pathidl pattern (`/greet/{name}`) and a
plain `http.HandlerFunc`. `router.Mount` translates the pattern to hertz's syntax (`/greet/:name`)
and registers each handler behind `adaptor.HertzHandler`, which builds the `*http.Request` from
the hertz request and writes what the handler outputs straight to the connection, chunked — so
the SSE rpc streams event by event. The generated handler reads path values through the
`httpsvr.RequestContext` that `router.NewRequestContext` returns, never through hertz.

### Errors are the application's call

`httpsvr`'s default error handler answers every failure with 500 and plain text. A request that
does not decode, bind or validate is the caller's mistake, so the example installs
`httpsvr.JSONErrorHandler`, which answers those with 400 and a JSON body: `ReadRequest` returns
them as a `*httpsvr.RequestError`, which is how the handler tells them from a failure to write
the response.

### Two things to know about the generator

- A `const int` becomes an `int64`, which does not compare with `len()`'s `int`. String-length
  limits are written as literals in the IDL for that reason.
- Every rpc needs `contentType` and the three timeout annotations, and a `meta.json` must sit
  next to the `.idl` files; the tool reads both from its working directory.

## Configuration

`conf/app.properties`:

```properties
spring.hertz.api.addr=127.0.0.1:8057
```

## Manual Testing

Regenerate after editing the IDL, then start the service and keep it running:
```bash
cd starter/starter-hertz/examples/idl
./idl/gen.sh
go run . -manual
```

In another terminal, run verification commands:
```bash
curl -i http://127.0.0.1:8057/greet/Ada
# -> 200, {"greeting":"Hello, Ada!"}

curl -i 'http://127.0.0.1:8057/greet/Ada?verbose=true'
# -> 200, {"greeting":"Hello, Ada, Ada!"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8057/orders
# -> 200, {"order_id":"ord-book","item":"book","count":2}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8057/orders
# -> 400, {"error":"validate error: validate failed on \"CreateOrderReq\": ..."}

curl -i 'http://127.0.0.1:8057/ticks?count=3'
# -> 200, text/event-stream, three events
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds the generator from the in-repo source, checks the committed generated code is
current, then builds and runs the example through `scripts/smoke/lib.sh`. The example
self-asserts every feature above with `smoke.Main` and prints `SMOKE OK` at the end; `check.sh`
requires that marker, then verifies that port 8057 no longer accepts connections after the
graceful exit. Exit code 0 means pass. Only the Go toolchain is needed.
