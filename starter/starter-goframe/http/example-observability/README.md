# starter-goframe/http Observability Example

One goframe HTTP instance on `:8020`, observed two ways with no external service: request metrics
scraped from a Prometheus endpoint, and a server span printed by the OpenTelemetry stdout exporter.
The self-test sends three requests, scrapes `/metrics`, and asserts both outputs before exiting.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. Metrics are already inside ghttp; they need a provider to become visible.** ghttp records
`http.server.request.total`, `...duration`, `...body_size` and `...active` in its request lifecycle,
but each record returns early while `gmetric.IsEnabled()` is false. Installing a global provider is
the whole switch:

```go
exporter, _ := prometheus.New(prometheus.WithoutCounterSuffixes(), prometheus.WithoutUnits())
provider, _ := otelmetric.NewProvider(otelmetric.WithReader(exporter))
provider.SetAsGlobal()
```

`otelmetric.NewProvider` re-initializes the metric objects ghttp created at package init, which is
why this must happen before requests are served (the example does it before `gs.RunSmoke`).

**2. otelmetric provides the scrape handler.** `otelmetric.PrometheusHandler` is bound at
`/metrics` on the same instance, so scraping goes through the same server and its requests are
instrumented too. The standard Prometheus text format is served, with names translated from the
goframe names:

```
http_server_request_total{error_code="0",http_request_method="GET",http_response_status_code="200",http_route="/hello",otel_scope_name="github.com/gogf/gf/v2/net/ghttp.Server",...} 3
http_server_request_duration_bucket{otel_scope_name="github.com/gogf/gf/v2/net/ghttp.Server",...}
```

`WithoutCounterSuffixes()` keeps the `.total` in the metric name from becoming a second `_total`.
`http_route` is the route pattern, not the concrete URL, so the label cardinality stays bounded.

**3. Tracing is already inside ghttp too.** `ghttp.NewServer` installs a tracing middleware that
extracts the W3C trace context, starts a server span, and names it after the route. It reads
`otel.GetTracerProvider()`; with the default noop provider it exports nothing. The example installs
an SDK provider with the stdout exporter, then asserts the printed span:

```go
exp, _ := stdouttrace.New(stdouttrace.WithWriter(io.MultiWriter(os.Stdout, observed)))
tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
otel.SetTracerProvider(tp)
```

`WithSyncer` exports each span as it ends, so no batching interval is involved. The output contains
`"Name": "/hello"` and `"SpanKind": 2` (server), which `check.sh` also greps from the process
stdout.

**4. The starter adds nothing here.** Both seams are native ghttp/gmetric/OTel. The single
`RegisterFunc` only mounts `/hello` and `/metrics`; no starter hook, no wrapper.

## Manual Testing

Terminal 1:
```bash
cd starter/starter-goframe/http/example-observability
go run . -manual
```

Terminal 2:
```bash
curl http://127.0.0.1:8020/hello
# -> Hello, observable!

curl http://127.0.0.1:8020/metrics | grep http_server_request_total
# -> http_server_request_total{...,http_route="/hello",...} 1
```

The terminal running the server also prints the span JSON for each request.

## Smoke Test

```bash
./check.sh
```

The example sends three requests, requires the `/hello` counter to read exactly `3`, checks the
histogram and ghttp instrumentation scope in the scrape, requires the exported span name and kind,
and checks that the listener is closed after shutdown. No external service is needed.

## Limitations

- **HTTP only.** goframe has no built-in gRPC call metrics; instrumenting `grpcx` means writing an
  interceptor yourself.
- **stdout is a demo exporter.** Production deployments use OTLP/Jaeger and a sampler; the example
  prints every span, and asserts on the printed JSON.
- **No collector or Prometheus server is involved.** `/metrics` is an ordinary HTTP endpoint in the
  Prometheus text format; nothing scrapes it outside the example.
- **The metric provider is process-global and installed once.** Ordering matters: it must be set
  before requests; changing it at runtime is not demoed.
- **Not a workspace module.** `gogf/otelmetric` v2.10.2 calls `runtime.Version()`, which the
  workspace-wide `go.opentelemetry.io/contrib` v0.68.0 turns into a constant. The example pins
  v0.63.0 in its own `go.mod`, so `check.sh` builds it with `GOWORK=off`.
