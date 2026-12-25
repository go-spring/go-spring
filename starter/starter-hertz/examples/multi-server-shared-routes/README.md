# starter-hertz Example

[English](README.md) | [中文](README_CN.md)

The shared-routes shape: two configured instances with the same routes and middleware. Each
entry still gets its own `Server` bean — the bean must carry the entry's name — but both beans
are the same `appServer` type, so the assembly is written once. A Server never branches on the
instance name it is handed (the name is opaque — `scripts/check-driver-name.sh` rejects it), so
both servers mount the same routes and middleware; what differs between them is `Config` —
here, the address. It runs without any backing service: the smoke client dials the two addresses
directly.

## Verification

`check.sh` runs the example in-process: two server beans (`api`, `admin`) built from
`spring.hertz.api` and `spring.hertz.admin` by the one `appServer` type, and a direct-dial
client. The assertions cover both instances' routes and the middleware on both; the script then
requires the `SMOKE OK` marker and confirms both listeners were released.

## Features

- **Multi-instance**: `spring.hertz.api` on :8052 and `spring.hertz.admin` on :8053, one `gs.Server`
  bean per entry, each named after its entry
- **One server type, two beans**: `api` and `admin` are both `appServer{}`; the bean must carry
  the entry's name, so a shared assembly is one type registered once per entry
- **Same assembly on every server**: the `Server` bean mounts the application's routes and middleware on
  each engine `Instance.Hertz` holds; the two instances differ only through `Config`
- **Routing**: `/echo/:name` path parameter + JSON response, `/greet` query parameter + JSON
  response
- **Middleware**: the application's own `X-App` response header, on both instances

## Configuration

`conf/app.properties`:

```properties
spring.hertz.api.addr=127.0.0.1:8052
spring.hertz.admin.addr=127.0.0.1:8053
```

```go
gs.Provide(func() StarterHertz.Server { return appServer{} }).Name("api")
gs.Provide(func() StarterHertz.Server { return appServer{} }).Name("admin")
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/examples/multi-server-shared-routes
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8052/echo/hertz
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
every feature above with `smoke.Main` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that ports 8052 and 8053 no longer accept connections after the graceful
exit. Exit code 0 means pass. No external service is needed.

## Contrast with the different-routes example

The sibling [`examples/multi-server-different-routes`](../multi-server-different-routes/) gives each
instance a server type of its own — the shape for servers whose routes differ.
