# starter-hertz Example

One instance serving an API defined in an IDL. **`idl/greet.idl` is the contract**: the routes,
how parameters bind, the validation rules and the OpenAPI document all come from it. `idl/gen.sh`
runs [`gs-http-gen`](../../../../gs/gs-http-gen) on it and produces framework-agnostic
routers (`greet.Routers`); the application implements the generated `GreetService`, and the
hertz bridge in `hertzidl.go` mounts the routers. No handler parses a parameter or checks a
rule by hand.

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
- **~165 lines of framework-specific code**: `hertzidl.go` is the only file that knows about
  hertz — more than on a net/http framework, because the bridge goes both ways

## How the pieces fit

```go
mountRouters(s.Hertz(), greet.Routers(&greetService{}, newRequestContext))
```

`greet.Routers` returns `[]httpsvr.Router` — method, a pathidl pattern (`/greet/{name}`) and a
plain `http.HandlerFunc`. The generated handlers are net/http code, and hertz is not a net/http
server, so the bridge goes both ways:

- **Request.** `toHTTPRequest` rebuilds the `*http.Request` they read — method, request URI,
  headers and body — from the hertz `RequestContext`, with a copied set of path params stored on
  its context so `newRequestContext` can recover it. The pattern is translated to hertz's syntax
  (`/greet/:name`) with `pathidl`.
- **Response.** `hertzResponseWriter` is the `http.ResponseWriter` they write through. Headers and
  status are copied onto the hertz response when the handler commits them; the body goes into a
  pipe whose read end is set as the response body stream.

The pipe is what makes the SSE rpc stream: a write on the handler's side is forwarded as hertz
reads it, so an event reaches the client when it is produced. The hertz handler returns only once
the generated handler has committed its status and headers, because that is when hertz serializes
them; the generated handler then runs beside it, and its context is cancelled when the client
goes away. The generated handler reads path values through that `httpsvr.RequestContext`, never
through hertz.

### Errors are the application's call

`httpsvr`'s default error handler answers every failure with 500 and plain text. A request that
does not decode, bind or validate is the caller's mistake, so the example installs an
`httpsvr.ErrorHandler` that answers those with 400 and a JSON body. The errors carry no type —
only the fixed message prefixes `httpsvr` wraps them with — so that is what it matches on.

### Two things to know about the generator

- A `const int` becomes an `int64`, which does not compare with `len()`'s `int`. String-length
  limits are written as literals in the IDL for that reason.
- Every rpc needs `contentType` and the three timeout annotations, and a `meta.json` must sit
  next to the `.idl` files; the tool reads both from its working directory.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8057
spring.hertz.api.driver=api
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
self-asserts every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh`
requires that marker, then verifies that port 8057 no longer accepts connections after the
graceful exit. Exit code 0 means pass. Only the Go toolchain is needed.
