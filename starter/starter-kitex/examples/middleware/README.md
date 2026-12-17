# starter-kitex Middleware Example

[English](README.md) | [中文](README_CN.md)

Shows Kitex's native middleware on both sides of a call. The starter installs
nothing: the application contributes the server middleware through `Driver`
and the client middleware through the client's own options.

## What it teaches

**1. Server middleware is a native `server.Option`.** The Driver's `options`
returns `server.WithMiddleware(countingServerMW)` plus the TTHeader meta handler;
the starter appends them after the configured options:

```go
gs.Provide(func(g *Greeter) StarterKitex.Driver { return &apiDriver{g: g} }).Name("api")

// options is the native option list the server is built with.
func (d *apiDriver) options(c StarterKitex.Config) ([]server.Option, error) {
	return []server.Option{
		server.WithMiddleware(countingServerMW),
		server.WithMetaHandler(transmeta.ServerTTHeaderHandler),
	}, nil
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, _ := d.options(c)
	srv, err := StarterKitex.NewServer(c, opts...) // the configured options, then these
	if err != nil {
		return nil, err
	}
	if err := echoservice.RegisterService(srv.Server(), &EchoServiceImpl{greeter: d.g}); err != nil {
		return nil, err
	}
	return srv, nil
}
```

**2. Client middleware is a native `client.Option`.** The example constructs its
own client with `client.WithMiddleware(countingClientMW)`, so the policy belongs
to the caller, not to the server.

**3. Both counters prove execution.** The example asserts each side's counter is
non-zero, so the middlewares really ran around the call.

**4. Business errors travel over TTHeader.** The `fail` request answers
`kerrors.NewBizStatusError(12001, ...)`; the client reads it back with
`kerrors.FromBizStatusError`, which needs the TTHeader handler on both sides.

## Configuration

```properties
spring.kitex.addr=127.0.0.1:8889
spring.kitex.driver=api
spring.kitex.name=echo-middleware
spring.kitex.compatible-unary-middleware=true
```

## Smoke test

```bash
./check.sh
```

The example self-asserts the call, both middlewares and the business error,
prints `SMOKE OK`, and `check.sh` asserts the port was released. No external
service is needed.
