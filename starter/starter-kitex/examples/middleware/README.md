# starter-kitex Middleware Example

[English](README.md) | [中文](README_CN.md)

Shows Kitex's native middleware on both sides of a call. The starter installs
nothing: the application passes the server middlewares to `NewInstance` in its
`Server` bean, and the client passes its own in its options.

## What it teaches

**1. Server middleware is a native `server.Option`.** The `Server` bean passes
three of them to `NewInstance`, which appends them after the configured
options:

```go
gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config,
		server.WithMiddleware(loggingMW),
		server.WithMiddleware(requestIDMW),
		server.WithMiddleware(blockMW),
	)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}
```

**2. Middlewares nest in the order given.** The first one is the outermost and
the handler is innermost; each runs again on the way out. The example records
every step of one call and asserts exactly this order:

```
client > logging > requestID > block > handler block < requestID < logging < client <
```

**3. A middleware can hand the handler something through the context.**
`requestIDMW` puts an id into the context. The handler reads it back and
answers `req-42: Go-Spring`.

**4. A middleware can answer without the handler.** For the message `blocked`,
`blockMW` returns an error and never calls `next`:

```
client > logging > requestID > block > block ! requestID < logging < client <
```

A thrift method's request is its generated args struct, here
`*echo.EchoServiceEchoArgs`; the declared parameter is its `Req` field.

**5. Client middleware is a native `client.Option`.** The example builds its
own client with `client.WithMiddleware(clientMW)`. It wraps the whole call, so
it runs outside everything the server does, and the policy belongs to the
caller.

## Configuration

```properties
spring.kitex.addr=127.0.0.1:8889
spring.kitex.name=echo-middleware
spring.kitex.compatible-unary-middleware=true
```

## Smoke Test

```bash
./check.sh
```

The example self-asserts the order, the value passed through the context and
the blocked request, prints `SMOKE OK`, and `check.sh` asserts the port was
released. No external service is needed.
