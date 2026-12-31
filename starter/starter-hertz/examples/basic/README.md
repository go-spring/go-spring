# starter-hertz Example

[English](README.md) | [中文](README_CN.md)

The simplest shape: one configured instance, one `Server` bean, two routes. The starter owns the
listener; the bean builds the engine with NewInstance and mounts the routes on it. No second instance, no middleware,
no TLS.

## Features

- One server entry, `spring.hertz.api`, listening on `127.0.0.1:8003`
- One `Server` bean named `api`, after the entry; an entry without a bean of its own fails to build
- The bean mounts `/ping` (plain text) and `/echo/:name` (JSON) on `Instance.Hertz`

## Configuration

`conf/app.properties`:

```properties
spring.hertz.api.addr=127.0.0.1:8003
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/examples/basic
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://127.0.0.1:8003/ping
# -> pong

curl http://127.0.0.1:8003/echo/hertz
# -> {"message":"Hello, hertz"}
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example calls both
routes with `smoke.Run` and prints `SMOKE OK` once the assertions pass; `check.sh` requires a
zero exit, then checks that port 8003 no longer accepts connections. Exit code 0 means pass. No
external service is needed.

## Where to go next

- [`../middleware`](../middleware/) — the same single instance, with the application's own
  middleware chain
- [`../multi-server-shared-routes`](../multi-server-shared-routes/) — two instances built
  by the same server type, one bean per entry
