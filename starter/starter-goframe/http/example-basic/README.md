# starter-goframe/http Example

Two goframe HTTP instances in one process, served by one `RegisterFunc` bean. The starter builds
the `*ghttp.Server` and owns the listener; the bean receives the instance name and mounts that
instance's routes and middleware on `Server.HTTP()`. Because one bean serves both entries,
neither entry needs a `register-func` key.

## Features

- **Two instances**: `api` on `:8000` and `admin` on `:8010`, each with its own `addr` and
  `name`
- **One `RegisterFunc`, name dispatch**: the bean switches on the name it is handed and mounts a
  different route set for each instance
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
