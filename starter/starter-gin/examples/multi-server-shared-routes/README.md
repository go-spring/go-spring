# starter-gin Example

[English](README.md) | [中文](README_CN.md)

Two configured instances with the same routes and middleware: the shared-routes shape. Each
entry needs a `Server` bean named after it, and both beans here are the same `appServer`
type, so the assembly is written once. A `Server` bean never branches on the instance name it
is handed (the name is opaque — `scripts/check-driver-name.sh` rejects it), so both servers
mount the same routes; what differs between them is `Config` — here, the address. It runs
without any backing service: the smoke client dials the two addresses directly.

## Verification

`check.sh` runs the example in-process: two server beans (`api`, `admin`) built from
`spring.gin.api` and `spring.gin.admin` through two beans of the same `appServer` type, and a direct-dial
client. The assertions cover both instances' routes and the middleware on both; the script then
requires a zero exit and confirms both listeners were released.

## Features

- **Multi-instance**: `spring.gin.api` on `127.0.0.1:8001` and `spring.gin.admin` on `127.0.0.1:8002`, one `gs.Server`
  bean per entry, each named after its entry
- **One server type, two beans**: `api` and `admin` are both `appServer{}`; the bean must carry
  the entry's name, so a shared assembly is one type registered once per entry
- **Same assembly on every server**: the `Server` bean mounts the application's routes and middleware on
  each engine `Instance.Engine` returns; the two instances differ only through `Config`
- **Routing**: `/gin/:name` path parameter + JSON response, `/greet` query parameter + JSON
  response
- **Middleware**: the application's own `X-App` response header, on both instances

## Configuration

`conf/app.properties`:

```properties
spring.gin.api.addr=127.0.0.1:8001
spring.gin.admin.addr=127.0.0.1:8002
```

```go
gs.Provide(func() StarterGin.Server { return appServer{} }).Name("api")
gs.Provide(func() StarterGin.Server { return appServer{} }).Name("admin")
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-gin/examples/multi-server-shared-routes
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8001/gin/gin
# -> {"message":"Hello, gin"}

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
zero exit, then verifies that ports 8001 and 8002 no longer accept connections after the graceful
exit. Exit code 0 means pass. No external service is needed.

## Contrast with the different-routes example

The sibling [`examples/multi-server-different-routes`](../multi-server-different-routes/) gives each
instance a server type of its own — the shape for servers whose routes differ.
