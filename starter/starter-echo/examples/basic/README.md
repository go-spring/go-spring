# starter-echo Example

[English](README.md) | [中文](README_CN.md)

The simplest shape: one configured instance, one `Server` bean, two routes. The starter owns
the listener; the bean builds the engine with NewInstance and mounts the routes on it. Nothing else is involved — no
second instance, no middleware beyond one header, no TLS.

## Verification

`check.sh` runs the example in-process: one server bean (`api`) built from `spring.echo.api` and a
`Server` bean that mounts `/echo/:name` and `/greet` on `Instance.Echo`. The assertions cover
both routes; the script then requires a zero exit and confirms the listener was released.

## Features

- **Single instance**: `spring.echo.api` on `127.0.0.1:8002`, one `gs.Server` bean named after the entry
- **`Server`**: the bean mounts a path-parameter route and a query-parameter route with a JSON
  response, plus the application's `X-App` header, on `Instance.Echo`
- **Bean named after the entry**: `spring.echo.api` is served by the `Server` bean named
  `api`; an entry without a bean of its own fails construction
- **Routing**: `/echo/:name` path parameter + JSON response, `/greet` query parameter + JSON response
- **Middleware**: the application's own `X-App` response header

## Configuration

`conf/app.properties`:

```properties
# Start an echo server called api on port 8002.
spring.echo.api.addr=127.0.0.1:8002
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-echo/examples/basic
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8002/echo/echo
# -> {"message":"Hello, echo"}

curl 'http://localhost:8002/greet?name=world'
# -> {"message":"Hi, world"}
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `smoke.Run` and prints `SMOKE OK` at the end; `check.sh` requires a
zero exit, then verifies that port 8002 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
