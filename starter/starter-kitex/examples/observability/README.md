# starter-kitex Observability Example

One Kitex call observed two ways, both installed by the `Driver` as native options: Prometheus
metrics from `kitex-contrib/monitor-prometheus`, and OpenTelemetry tracing from
`kitex-contrib/obs-opentelemetry` exported over OTLP to Jaeger. The starter and the service code
know nothing about either backend.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. Observability is a `server.Option` in the `Driver`.** The starter builds a bare server;
the Driver's `options` returns the two contrib suites, which the starter appends after the
configured options:

```go
gs.Provide(func() StarterKitex.Driver { return apiDriver{} }).Name("api")

// options is the native option list the server is built with.
func (apiDriver) options(c StarterKitex.Config) ([]server.Option, error) {
	opts := []server.Option{
		server.WithTracer(prometheus.NewServerTracer("127.0.0.1:9090", "/metrics",
			prometheus.WithEnableGoCollector(true))),
	}
	return append(opts, tracing.NewServerSuite().Options()...), nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, _ := apiDriver{}.options(c)
	srv, err := StarterKitex.NewServer(c, opts...) // the configured options, then these
	if err != nil {
		return nil, err
	}
	if err := echoservice.RegisterService(srv.Server(), &EchoServiceImpl{}); err != nil {
		return nil, err
	}
	return srv, nil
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

**3. The provider owns the exporter, the suites own the hooks.** `provider.NewOpenTelemetryProvider`
installs the global tracer provider and the OTLP gRPC exporter; `tracing.NewServerSuite()` and
`tracing.NewClientSuite()` each return native options that add the OpenTelemetry middleware and the
TTHeader/HTTP2 meta handlers. Both sides must install the suite: the client span and the server span
join only when the span context travels in the request.

```go
p := provider.NewOpenTelemetryProvider(
    provider.WithServiceName("starter-kitex-examples/observability"),
    provider.WithExportEndpoint("127.0.0.1:4317"),
    provider.WithEnableTracing(true),
    provider.WithEnableMetrics(false), // metrics come from the Prometheus tracer
    provider.WithInsecure(),
)
```

**4. The exported span is the generated invocation.** The server span is named
`<thrift namespace>.<service>/<method>` — `echo.EchoService/Echo` here — and carries
`rpc.system=kitex`, `rpc.service` and `rpc.method`. Jaeger indexes it under the configured
`service.name`.

**5. The suites need a compatible unary middleware chain.** The starter builds the native server
itself instead of calling the generated `NewServer`, so the config enables
`compatible-unary-middleware`.

## Layout

- `idl/echo.thrift`: the service
- `kitex_gen/`: the generated stubs
- `main.go`: the extension functions, the handler and the self-test
- `docker-compose.yml`: Jaeger 1.76 with its OTLP gRPC collector on 4317

## Configuration

```properties
spring.kitex.addr=127.0.0.1:8893
spring.kitex.driver=api
spring.kitex.name=echo-observability
spring.kitex.compatible-unary-middleware=true
```

The example runs on the host; `JAEGER_OTLP_ADDR` (default `127.0.0.1:4317`) points it at the
collector.

## What the self-test asserts

- three `Echo` calls succeed;
- `GET http://127.0.0.1:9090/metrics` contains `kitex_server_throughput`, the
  `method="Echo"` and `status="succeed"` labels, `kitex_server_latency_us_bucket`, and
  `go_goroutines`, and the successful throughput counter is at least 4 (the readiness call plus
  the three assertions);
- Jaeger's `/api/traces?service=starter-kitex-examples/observability` returns a non-empty `data`
  array holding the `echo.EchoService/Echo` server span (`span.kind=server`), after polling the
  batch exporter's flush.

## Manual Testing

Terminal 1, start Jaeger and keep it running:

```bash
docker-compose -p starter-kitex-observability -f docker-compose.yml up -d jaeger
```

Terminal 2, start the example:

```bash
cd starter/starter-kitex/examples/observability
go run . -manual
```

In a third terminal:

```bash
curl 127.0.0.1:9090/metrics | grep kitex_server
open http://127.0.0.1:16686          # select starter-kitex-examples/observability
```

Press `Ctrl+C` to stop the service, then `docker-compose -p starter-kitex-observability -f docker-compose.yml down -v`.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Jaeger through `scripts/smoke/lib.sh`, waits for the UI port, runs the example,
and lets the lib remove the compose project. The example self-asserts metrics and tracing and exits
non-zero on failure. Needs docker; skipped gracefully without it.

## Regenerating the Thrift stubs

After editing `idl/echo.thrift`:

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```
