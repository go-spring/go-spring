# starter-go-zero/rest Example

[English](README.md) | [中文](README_CN.md)

One go-zero REST server following the starter's model: a native `RestConf` file
owns every native field, the entry owns the endpoint, and a `Server` bean
mounts the routes. The app self-asserts with a real HTTP client and exits
non-zero on failure.

## What it teaches

**1. Native configuration stays native.** `conf/api.yaml` is a go-zero config
loaded by `conf.Load`, so `Timeout`, the built-in middleware switches and the
rest of `RestConf` use go-zero's own keys. The starter adds no parallel keys:

```yaml
Name: greet
Mode: dev
Host: 127.0.0.1
Port: 8888
Timeout: 200
```

The file must be loadable on its own (go-zero requires `Name`, `Host`, `Port`);
`spring.go-zero-rest.addr` then replaces the endpoint.

**2. The Server bean is an injected bean.** Its constructor takes the handler
bean, so the routes render the injected `Greeter` rather than a package global.
Its `Build` calls `NewInstance` and mounts the routes on the native server that
comes back:

```go
gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} })
gs.Provide(func(g *Greeter) StarterGoZeroREST.Server { return &apiServer{g: g} }).Name("go-zero-rest")

func (d *apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	routes(instance.REST, d.g)
	return instance, nil
}
```

**3. go-zero's own response helpers.** `httpx.OkJson` writes the success body.
`httpx.ErrorCtx` runs the process-wide renderer installed with
`httpx.SetErrorHandler`, which turns a typed business error into its own status
and JSON body.

**4. Native middleware, native behaviour.** The file's `Timeout: 200` makes
go-zero's timeout middleware cut `/slow` with a 500 before the handler returns.
The starter neither implements nor mirrors the timeout.

**5. Graceful stop.** `check.sh` runs the binary in manual mode, sends
`SIGTERM`, and requires exit 0 with the listener closed. Go-Spring's `Stop` runs
go-zero's process-wide shutdown phase.

## Routes

| Route | Result |
| --- | --- |
| `GET /greet?name=world` | `200 {"message":"Hi, world"}` |
| `GET /fail` | `418 {"code":418,"message":"greeting refused"}` |
| `GET /slow` | `500 {"message":"context deadline exceeded"}` from the native timeout middleware |

## Configuration

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.config-file=conf/api.yaml
```

## Manual testing

Terminal 1:

```bash
cd starter/starter-go-zero/rest/examples/basic
go run . -manual
```

Terminal 2:

```bash
curl 'http://127.0.0.1:8888/greet?name=world'
curl -i 'http://127.0.0.1:8888/fail'
curl -i 'http://127.0.0.1:8888/slow'
```

Press `Ctrl+C` to stop.

## Smoke test

```bash
./check.sh
```

`check.sh` builds the example, runs the self-assertions, requires the `SMOKE OK`
marker, then repeats the process in manual mode to assert a graceful `SIGTERM`
stop. Exit code 0 means pass; no external service is needed.
