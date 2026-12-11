# starter-goframe/http Example

Two goframe HTTP instances in one process. Each is assembled by the `Driver` bean its
`spring.goframe-http.<name>.driver` key names; the starter itself mounts nothing.

## Features

- **Two instances**: `api` on `:8000` and `admin` on `:8010`, each with its own `addr`, `name` and
  `driver` — the three config keys are all overridden from their defaults
- **Two Driver shapes**: `apiDriver` embeds `DefaultDriver` and ADDs routes and middleware;
  `adminDriver` REPLACEs the assembly by building `*ghttp.Server` itself and returning it through
  `NewServer`
- **Injected Driver beans**: each Driver is constructed with a `greeter` bean, so the two instances
  answer with different words and tags — proof that the `driver` key selected the intended bean
- **Application middleware**: `ghttp.MiddlewareHandlerResponse` wraps typed handlers into a
  `{code,message,data}` envelope; a second middleware reports `X-Server-Name` and `X-Server-Tag`
- **Typed handler**: `GET /greet?name=Go-Spring` returns the envelope
  `{"code":0,"message":"OK","data":{"message":"Hello, Go-Spring!"}}`
- **Error path**: `GET /error` on the admin instance writes status `418` and its own JSON body;
  `MiddlewareHandlerResponse` leaves an existing response buffer untouched
- **Graceful shutdown**: after `gs.RunSmoke` returns, the example dials both ports and fails unless
  they are closed

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-goframe/http/example-basic
go run . -manual
```

Terminal 2:
```bash
curl http://127.0.0.1:8000/hello
# -> Hello World!

curl -i http://127.0.0.1:8000/greet?name=Go-Spring
# -> {"code":0,"message":"OK","data":{"message":"Hello, Go-Spring!"}}

curl http://127.0.0.1:8010/hello
# -> Admin says hello!

curl -i http://127.0.0.1:8010/error
# -> HTTP/1.1 418 I'm a teapot ... {"code":1001,"message":"teapot"}
```

Press Ctrl+C to stop; the example then checks both listeners are closed.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.
