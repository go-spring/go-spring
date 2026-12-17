# starter-hertz Example

Two configured instances built by ONE `Driver` bean: the family-level selection shape. The
application contributes a single `app` Driver and names it once in `spring.hertz.default-driver`,
so neither entry writes a `driver` key. A Driver never branches on the instance name it is
handed (the name is opaque — `scripts/check-driver-name.sh` rejects it), so both servers mount
the same routes and middleware; what differs between them is `Config` — here, the address. It
runs without any backing service: the smoke client dials the two addresses directly.

## Verification

`check.sh` runs the example in-process: two server beans (`api`, `admin`) built from
`spring.hertz.api` and `spring.hertz.admin` through the one `app` Driver, and a direct-dial
client. The assertions cover both instances' routes and the middleware on both; the script then
requires the `SMOKE OK` marker and confirms both listeners were released.

## Features

- **Multi-instance**: `spring.hertz.api` on :8052 and `spring.hertz.admin` on :8053, one `gs.Server`
  bean per entry, each named after its entry
- **One `Driver`, selected once**: `spring.hertz.default-driver=app` applies to every entry with
  no `driver` key of its own — the form an organization's baseline uses for "all our hertz
  servers share a driver"
- **Same assembly on every server**: the Driver mounts the application's routes and middleware on
  each engine `Server.Hertz()` returns; the two instances differ only through `Config`
- **Routing**: `/hertz/:name` path parameter + JSON response, `/greet` query parameter + JSON
  response
- **Middleware**: the application's own `X-App` response header, on both instances

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.hertz.default-driver=app

spring.hertz.api.addr=127.0.0.1:8052
spring.hertz.admin.addr=127.0.0.1:8053
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/examples/multi-server-default-driver
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8052/hertz/hertz
# -> {"message":"Hello, hertz"}

curl 'http://localhost:8053/greet?name=world'
# -> {"message":"Hi, world"}
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that ports 8052 and 8053 no longer accept connections after the graceful
exit. Exit code 0 means pass. No external service is needed.

## Contrast with the named-driver example

The sibling [`examples/multi-server-named-driver`](../multi-server-named-driver/) gives each
instance its own `Driver` bean — the shape for servers whose routes differ — and selects it
explicitly through `driver`.
