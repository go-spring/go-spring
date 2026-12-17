# starter-echo Example

One configured instance whose routes and middleware are mounted by a single `Driver`
bean. The bean receives the instance name and mounts everything on `Server.Echo()`; the
starter owns the listener, timeouts and TLS. The entry names it through `driver`: the starter's bundled `DefaultDriver` is
registered beside it, so an empty key would be ambiguous.

## Verification

`check.sh` runs the example in-process: one server built from `spring.echo.api` and a
`Driver` bean that mounts the example's routes and middleware on `Server.Echo()`. The
assertions cover the path-parameter route, the query-parameter route and the application's
middleware; the script then confirms the listener was released.

## Features

- **Instance**: `spring.echo.api` on :8002
- **`Driver`**: the bean mounts routes and the application's own middleware on
  `Server.Echo()`
- **Routing**: `/echo/:name` path parameter + JSON response, `/greet` query parameter + JSON response
- **Middleware**: the application's own `X-App` response header

## Configuration

`conf/app.properties`:

```properties
# Disable Go-Spring's built-in HTTP server so the echo server owns the port.
spring.http.server.enabled=false

# One instance whose routes are mounted by the application Driver bean (driver.go).
spring.echo.api.addr=:8002
spring.echo.api.driver=api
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
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 8002 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
