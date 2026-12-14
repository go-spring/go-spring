# starter-echo Example

Two configured instances served by one `RegisterFunc` bean: the centralized shape. The bean
receives the instance name and mounts that instance's routes and middleware on `Server.Echo()`
— `api` carries the example's routes, `admin` only a health route — while the starter owns the
listener, timeouts and TLS. It runs without any backing service: the smoke client dials the two
addresses directly.

## Verification

`check.sh` runs the example in-process: two server beans (`api`, `admin`) built from
`spring.echo.api` and `spring.echo.admin`, one `RegisterFunc` bean dispatching on `name`, and a
direct-dial client. The assertions cover both instances' routes and the middleware scope; the
script then requires the `SMOKE OK` marker and confirms both listeners were released.

## Features

- **Multi-instance**: `spring.echo.api` on :8023 and `spring.echo.admin` on :8024, one `gs.Server`
  bean per entry, each named after its entry
- **One `RegisterFunc`, name dispatch**: the bean switches on the name it is handed — `api`
  mounts routes and middleware, `admin` mounts only a health route
- **Single `RegisterFunc` bean**: because it is the only one, neither entry needs a
  `register-func` key (an empty key means the single bean in the container)
- **Routing**: `/echo/:name` path parameter + JSON response, `/greet` query parameter + JSON
  response
- **Middleware**: the application's own `X-App` response header on the api instance only
- **RegisterFunc is required**: a configured entry without a `RegisterFunc` bean fails at startup
  instead of silently serving nothing

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.echo.api.addr=:8023
spring.echo.admin.addr=:8024
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-echo/examples/multi-server-dispatch
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8023/echo/echo
# -> {"message":"Hello, echo"}

curl 'http://localhost:8023/greet?name=world'
# -> {"message":"Hi, world"}

curl http://localhost:8024/health
# -> ok
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that ports 8001 and 8002 no longer accept connections after the graceful
exit. Exit code 0 means pass. No external service is needed.

## Contrast with the named-register example

The sibling [`examples/multi-server-named-register`](../multi-server-named-register/) gives each
instance its own named `RegisterFunc` bean and selects it explicitly through `register-func`.
