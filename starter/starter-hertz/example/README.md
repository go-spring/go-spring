# starter-hertz Example

One configured instance whose routes and middleware are mounted by a single `RegisterFunc`
bean. The bean receives the instance name and mounts everything on `Server.Hertz()`; the
starter owns the listener, timeouts and TLS. A single `RegisterFunc` bean serves the only
instance, so the entry needs no `register-func` key.

## Features

- **Instance**: `spring.hertz.api` on :8003
- **`RegisterFunc`**: the bean mounts routes and the application's own middleware on
  `Server.Hertz()`
- **Routing**: `/echo/:name` path parameter + JSON response, `/greet` query parameter + JSON response
- **Middleware**: the application's own `X-App` response header
- **No bean, no server**: without a `RegisterFunc` bean the starter creates no server

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/example
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8003/echo/hertz
# -> {"message":"Hello, hertz"}

curl 'http://localhost:8003/greet?name=world'
# -> {"message":"Hi, world"}
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
