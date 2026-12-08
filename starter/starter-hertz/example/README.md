# starter-hertz Example

The application exports the server itself and mounts its routes through the
`RouterRegister` passed to `StarterHertz.NewServer`.

## Features

- **Routing**: `/echo/:name` path parameter + JSON response
- **Routing**: `/greet` query parameter + JSON response
- **Middleware**: the application's own `X-App` response header

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/example
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8003/echo/hertz
# -> {"message":"Hello, hertz"}

curl 'http://localhost:8003/greet?name=world'
# -> {"message":"Hi, world"}

curl -v http://localhost:8003/echo/hertz 2>&1 | grep -i x-app
# -> X-App: go-spring
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
