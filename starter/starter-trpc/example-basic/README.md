# starter-trpc Example

The tRPC side is configured entirely in `trpc_go.yaml`, the way tRPC-Go documents it; Go-Spring
provides the lifecycle and the beans.

## Features

- **Native framework config**: `trpc_go.yaml` defines listening, filters, the client backend, the admin
  server and a plugin; the starter starts it the way `trpc.NewServer` does
- **Client with no option**: `greet.NewGreetServiceClientProxy()` takes nothing — address and timeout come
  from the file's `client.service`
- **Ecosystem filter**: `recovery` (import `trpc-filter/recovery`, name it under `filter`) turns a handler
  panic into error code 31, and the server keeps serving
- **Timeout**: the file gives the backend 200ms; the `slow` request times out on the client with
  `TRPC_CLIENT_INVOKE_TIMEOUT_ERR`
- **Business error code**: `refuse` answers with `errs.New(12001, ...)`, the way a business failure reaches
  the framework; the caller reads it back with `errs.Code`
- **Asynchronous work**: `async` replies at once and finishes its work in `trpc.Go`, which clones the
  request context — the request's own context is cancelled once the handler returns — and bounds the
  goroutine's life; an admin command shows when the work finished
- **Custom plugin + filter**: `greeting.go` is a plugin in the ecosystem's shape — it reads
  `plugins.greeting.default.word` and registers the server filter that hands the word to handlers
- **Metadata**: the client sends `x-from`, the handler answers with `x-echo` through `trpc.SetMetaData`
- **Admin**: the file opens port 11014; the example asserts `/is_healthy/`, `/cmds` and its own
  `/cmds/greet/hits`
- **Registration**: the app hands the starter one `StarterTRPC.RegisterFunc` function, built with the `Counter` bean
  injected; it registers the service on the server the way it would on `trpc.NewServer()`'s result, and adds the
  admin command
- **A second service in the same process**: `EchoService` has its own entry in `trpc_go.yaml` and its own port,
  and the same `RegisterFunc` registers both services
- **Client-side unary filter**: `clientfilter.go` registers a filter by name, and the Greet backend names it under
  `client.filter`; the filter adds request metadata the handler echoes back
- **Compression**: the Echo backend sets `compression: 1` (gzip); a 4KB payload round-trips through it
- **Per-call option overrides the file**: `client.WithTimeout(50ms)` on one call replaces the file's 200ms

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-trpc/example-basic
go run . -manual
```

Terminal 2:
```bash
# admin
curl http://127.0.0.1:11014/cmds
curl http://127.0.0.1:11014/is_healthy/
curl http://127.0.0.1:11014/cmds/greet/hits

# change a filter's behavior without a rebuild: raise the log level to debug
curl http://127.0.0.1:11014/cmds/loglevel?logger=default -XPUT -d value="debug"
```

Call `trpc.helloworld.greet.GreetService/Greet` on `127.0.0.1:8000` with any tRPC client; the
response is `{"greeting":"Welcome,<name>!"}` (`Welcome` is `plugins.greeting.default.word` in
`trpc_go.yaml`).

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.
