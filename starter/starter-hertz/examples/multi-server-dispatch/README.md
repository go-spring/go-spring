# starter-hertz Example

Two configured instances served by one `RegisterFunc` bean: the centralized shape. The bean
receives the instance name and mounts that instance's routes and middleware on `Server.Hertz()`
— `api` carries the example's routes, `admin` only a health route — while the starter owns the
listener, timeouts and TLS. It runs without any backing service: the smoke client dials the two
addresses directly.

## Verification

`check.sh` runs the example in-process: two server beans (`api`, `admin`) built from
`spring.hertz.api` and `spring.hertz.admin`, one `RegisterFunc` bean dispatching on `name`, and a
direct-dial client. The assertions cover both instances' routes and the middleware scope; the
script then requires the `SMOKE OK` marker and confirms both listeners were released.

## Features

- **Multi-instance**: `spring.hertz.api` on 127.0.0.1:8052 and `spring.hertz.admin` on 127.0.0.1:8053, one `gs.Server`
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

spring.hertz.api.addr=127.0.0.1:8052
spring.hertz.admin.addr=127.0.0.1:8053
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/examples/multi-server-dispatch
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://127.0.0.1:8052/echo/hertz
# -> {"message":"Hello, hertz"}

curl 'http://127.0.0.1:8052/greet?name=world'
# -> {"message":"Hi, world"}

curl http://127.0.0.1:8053/health
# -> ok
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

## Contrast with the named-register example

The sibling [`examples/multi-server-named-register`](../multi-server-named-register/) gives each
instance its own named `RegisterFunc` bean and selects it explicitly through `register-func`.
