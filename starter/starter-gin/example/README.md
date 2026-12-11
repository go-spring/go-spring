# starter-gin Example

Two configured instances, each assembled through the `Driver` bean its `driver` key names.
The starter mounts no routes, so the drivers do: `apiDriver` adds routes to the standard
assembly, `adminDriver` replaces the assembly with its own engine and `http.Server`.

## Features

- **Multi-instance**: `spring.gin.api` on :8001 and `spring.gin.admin` on :8002
- **Driver (add)**: `apiDriver` embeds `DefaultDriver` and mounts routes on `Server.Engine()`
- **Driver (replace)**: `adminDriver` builds the engine itself and returns `StarterGin.NewServer(...)`
- **Routing**: `/echo/:name` path parameter + JSON response, `/greet` query parameter + JSON response
- **Middleware**: the application's own `X-App` response header on the api instance

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/example
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://localhost:8001/echo/gin
# -> {"message":"Hello, gin"}

curl 'http://localhost:8001/greet?name=world'
# -> {"message":"Hi, world"}

curl http://localhost:8002/health
# -> ok
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
