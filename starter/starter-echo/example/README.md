# starter-echo Example

One configured instance, assembled through the `Driver` bean its `driver` key names. The
starter mounts no routes, so the driver does: `apiDriver` adds routes to the standard
assembly and mounts them on `Server.Echo()`.

## Features

- **Instance**: `spring.echo.api` on :8002
- **Driver (add)**: `apiDriver` embeds `DefaultDriver` and mounts routes on `Server.Echo()`
- **Routing**: `/echo/:name` path parameter + JSON response, `/greet` query parameter + JSON response
- **Middleware**: the application's own `X-App` response header

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/example
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8002/echo/echo
# -> {"message":"Hello, echo"}

curl 'http://localhost:8002/greet?name=world'
# -> {"message":"Hi, world"}
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
