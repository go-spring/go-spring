# starter-kitex Observability Example

One Kitex call observed two ways, both installed by the `Server` bean as native options: Prometheus
metrics from `kitex-contrib/monitor-prometheus`, and OpenTelemetry tracing from
`kitex-contrib/obs-opentelemetry` exported to stdout with the standard stdout exporter. The example
is fully self-contained; the starter and the service code know nothing about either backend.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. Observability is a `server.Option` in the `Server` bean.** The starter builds a bare
server; the Server bean passes the two contrib suites to `NewInstance`, which appends them
after the configured options:

```go
gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, runtime *inbound.Runtime) (*StarterKitex.Instance, error) {
	opts := []server.Option{
		server.WithTracer(prometheus.NewServerTracer("127.0.0.1:9090", "/metrics",
			prometheus.WithEnableGoCollector(true))),
	}
	opts = append(opts, tracing.NewServerSuite().Options()...)
	instance, err := StarterKitex.NewInstance(config, opts...) // the configured options, then these
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}
```

**2. The Prometheus tracer serves its own HTTP endpoint.** `NewServerTracer(addr, path, opts...)`
returns a `stats.Tracer`, starts an HTTP server on `addr`, and registers `path` on
`http.DefaultServeMux`. It must be created once per process. The metric names come from
`monitor-prometheus/tracer.go`:

| Metric | Type | Labels |
| --- | --- | --- |
| `kitex_server_throughput` | counter | `caller`, `callee`, `method`, `status`, `retry` |
| `kitex_server_latency_us` | histogram | the same labels |

`status` is `succeed` or `error`. With `WithEnableGoCollector(true)` the endpoint also carries the
Go runtime metrics, for example `go_goroutines`.

**3. The example installs the exporter; the suites own the hooks.** `main` installs the global
tracer provider with `stdouttrace` and `sdktrace.NewTracerProvider`, and sets the global propagator
to `propagation.TraceContext{}`. `tracing.NewServerSuite()` and `tracing.NewClientSuite()` each
return native options that add the OpenTelemetry middleware and the TTHeader/HTTP2 meta handlers.
Both sides must install the suite: the client span and the server span join only when the span
context travels in the request.

```go
exp, err := stdouttrace.New(stdouttrace.WithPrettyPrint())
tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
otel.SetTracerProvider(tp)
otel.SetTextMapPropagator(propagation.TraceContext{})
```

**4. The exported span is the generated invocation.** The server span is named
`<thrift namespace>.<service>/<method>` — `echo.EchoService/Echo` here — and carries
`rpc.system=kitex`, `rpc.service` and `rpc.method`. The in-process stdout exporter prints it.

**5. The suites need a compatible unary middleware chain.** The starter builds the native server
itself instead of calling the generated `NewServer`, so the config enables
`compatible-unary-middleware`.

## Layout

- `idl/echo.thrift`: the service
- `kitex_gen/`: the generated stubs
- `main.go`: the Server bean, the handler, the stdout exporter and the self-test
- `conf/app.properties`: the server's addr, name and `compatible-unary-middleware`

## Configuration

```properties
spring.kitex.addr=127.0.0.1:8888
spring.kitex.name=echo-observability
spring.kitex.compatible-unary-middleware=true
```

The example is fully self-contained; it needs no external service or docker.

## What the self-test asserts

- three `Echo` calls succeed;
- `GET http://127.0.0.1:9090/metrics` contains `kitex_server_throughput`, the
  `method="Echo"` and `status="succeed"` labels, `kitex_server_latency_us_bucket`, and
  `go_goroutines`, and the successful throughput counter is at least 4 (the readiness call plus
  the three assertions);
- `check.sh` additionally asserts that stdout holds the `echo.EchoService/Echo` server span and
  the `_app_kitex_access` access log line.

## Manual Testing

Start the example from its directory:

```bash
cd starter/starter-kitex/examples/observability
go run . -manual
```

Stdout shows the server span and the access log line; while the service runs, inspect the metrics
from another terminal:

```bash
curl 127.0.0.1:9090/metrics | grep kitex_server
```

Press `Ctrl+C` to stop the service.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example through `scripts/smoke/lib.sh`, then greps stdout for the server span
and the access log line; the example self-asserts metrics and exits non-zero on failure. No
external service is needed.

## Regenerating the Thrift stubs

After editing `idl/echo.thrift`:

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./idl/gen.sh
```
