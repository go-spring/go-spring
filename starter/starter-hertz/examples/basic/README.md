# starter-hertz Example

The simplest shape: one configured instance, one `RegisterFunc` bean, two routes. The starter owns
the listener; the bean mounts the routes on the engine it is handed. Nothing else is involved — no
second instance, no middleware, no TLS.

## Verification

`check.sh` runs the example in-process: one server bean (`api`) built from `spring.hertz.api` and a
`RegisterFunc` bean that mounts `/ping` and `/echo/:name` on `Server.Engine()`. The assertions cover
both routes; the script then requires the `SMOKE OK` marker and confirms the listener was released.

## Features

- **Single instance**: `spring.hertz.api` on :8003, one `gs.Server` bean named after the entry
- **`RegisterFunc`**: the bean mounts a plain-text route and a path-parameter route with a JSON
  response on `Server.Engine()`
- **No `register-func` key**: the bean is the only one, and an empty key means the single
  `RegisterFunc` bean in the container

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=:8003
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

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
both routes with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that marker,
then verifies that port 8003 no longer accepts connections after the graceful exit. Exit code 0
means pass. No external service is needed.

## Where to go next

- [`../middleware`](../middleware/) — the same single instance, with the application's own
  middleware chain
- [`../multi-server-dispatch`](../multi-server-dispatch/) — two instances, one dispatching
  `RegisterFunc`
