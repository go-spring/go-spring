# starter-gin Example

[English](README.md) | [中文](README_CN.md)

The simplest shape: one configured instance, one `Server` bean, two routes. The starter owns
the listener; the bean builds the engine with NewInstance and mounts the routes on it. Nothing else is involved — no
second instance, no middleware, no TLS.

## Verification

`check.sh` runs the example in-process: one server bean (`api`) built from `spring.gin.api` and a
`Server` bean that mounts `/ping` and `/echo/:name` on `Instance.Engine`. The assertions cover
both routes; the script then requires a zero exit and confirms the listener was released.

## Features

- **Single instance**: `spring.gin.api` on :8020, one `gs.Server` bean named after the entry
- **`Server`**: the bean mounts a plain-text route and a path-parameter route with a JSON
  response on `Instance.Engine`
- **Bean named after the entry**: `spring.gin.api` is served by the `Server` bean named
  `api`; an entry without a bean of its own fails construction

## Configuration

`conf/app.properties`:

```properties
spring.gin.api.addr=127.0.0.1:8020
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-gin/examples/basic
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://127.0.0.1:8020/ping
# -> pong

curl http://127.0.0.1:8020/echo/gin
# -> {"message":"Hello, gin"}
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
both routes with `smoke.Run` and prints `SMOKE OK` at the end; `check.sh` requires a zero exit,
then verifies that port 8020 no longer accepts connections after the graceful exit. Exit code 0
means pass. No external service is needed.

## Where to go next

- [`../middleware`](../middleware/) — the same single instance, with the application's own
  middleware chain
- [`../multi-server-shared-routes`](../multi-server-shared-routes/) — two instances built
  by the same server type, one bean per entry
