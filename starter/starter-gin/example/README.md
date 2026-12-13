# starter-gin Example

Two configured instances served by one `RegisterFunc` bean. The bean receives the instance
name and mounts that instance's routes and middleware on `Server.Engine()`; the starter still
owns the listener, timeouts and TLS. Because one bean serves both entries, neither entry needs
a `register-func` key.

## Features

- **Multi-instance**: `spring.gin.api` on :8001 and `spring.gin.admin` on :8002
- **One `RegisterFunc`, name dispatch**: the bean switches on the name it is handed — `api`
  mounts routes and middleware, `admin` mounts only a health route
- **Routing**: `/echo/:name` path parameter + JSON response, `/greet` query parameter + JSON response
- **Middleware**: the application's own `X-App` response header on the api instance only
- **Single `RegisterFunc` bean**: empty `register-func` is fine because it is the only one; without
  any `RegisterFunc` bean the starter creates no server

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-gin/example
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
