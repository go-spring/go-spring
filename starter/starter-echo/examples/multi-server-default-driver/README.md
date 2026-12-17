# starter-echo Example

Two configured instances built by ONE `Driver` bean: the family-level selection shape. The
application contributes a single `app` Driver and names it once in `spring.echo.default-driver`,
so neither entry writes a `driver` key. A Driver never branches on the instance name it is
handed (the name is opaque — `scripts/check-driver-name.sh` rejects it), so both servers mount
the same routes and middleware; what differs between them is `Config` — here, the address. It
runs without any backing service: the smoke client dials the two addresses directly.

## Verification

`check.sh` runs the example in-process: two server beans (`api`, `admin`) built from
`spring.echo.api` and `spring.echo.admin` through the one `app` Driver, and a direct-dial
client. The assertions cover both instances' routes and the middleware on both; the script then
requires the `SMOKE OK` marker and confirms both listeners were released.

## Features

- **Multi-instance**: `spring.echo.api` on :8023 and `spring.echo.admin` on :8024, one `gs.Server`
  bean per entry, each named after its entry
- **One `Driver`, selected once**: `spring.echo.default-driver=app` applies to every entry with
  no `driver` key of its own — the form an organization's baseline uses for "all our echo
  servers share a driver"
- **Same assembly on every server**: the Driver mounts the application's routes and middleware on
  each engine `Server.Echo()` returns; the two instances differ only through `Config`
- **Routing**: `/echo/:name` path parameter + JSON response, `/greet` query parameter + JSON
  response
- **Middleware**: the application's own `X-App` response header, on both instances

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.echo.default-driver=app

spring.echo.api.addr=127.0.0.1:8023
spring.echo.admin.addr=127.0.0.1:8024
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-echo/examples/multi-server-default-driver
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8023/echo/echo
# -> {"message":"Hello, echo"}

curl 'http://localhost:8024/greet?name=world'
# -> {"message":"Hi, world"}
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that ports 8023 and 8024 no longer accept connections after the graceful
exit. Exit code 0 means pass. No external service is needed.

## Contrast with the named-driver example

The sibling [`examples/multi-server-named-driver`](../multi-server-named-driver/) gives each
instance its own `Driver` bean — the shape for servers whose routes differ — and selects it
explicitly through `driver`.
