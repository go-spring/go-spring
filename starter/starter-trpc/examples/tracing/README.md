# starter-trpc Tracing Example

Every tRPC call is traced by the official `opentelemetry` filter and exported over OTLP to
Jaeger; the handler opens a span of its own, so one trace shows the framework's view and the
application's side by side.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. Tracing is one filter and one plugin.** Import `trpc-opentelemetry/oteltrpc` for its side
effects and name `opentelemetry` under both `server.filter` and `client.filter`. This process is
both the server and the client, so one call leaves a server span and a client span in one trace.

**2. Traces leave as OTLP**: `addr` may be anything that speaks the protocol. The example points
it at Jaeger's own collector (port 4317), with no OpenTelemetry Collector in between.

**3. The service name is `app` plus `server` from trpc_go.yaml, joined with a dot** — here
`go-spring.starter-trpc-example-tracing`. That is what to look for in Jaeger.

**4. The application's own span is plain OTel API**: `otel.Tracer("greet").Start(ctx,
"greet.compose")`. The tracer comes from the global provider the plugin installed; the code names
no backend.

**5. A business error is flagged.** A handler answering `errs.New(12001, ...)` leaves its server
span and the client span tagged `error=true` with `trpc.status_code=12001` — one more reason to
report business failures through `errs.New`.

**6. Sampling is the setting to care about.** The plugin's default fraction is one in a thousand; the example sets `fraction: 1` to trace every call. Production sets a
fraction to match its traffic.

**7. The plugin's metrics and logs target a platform of their own** — a cluster address, a tenant
ID, an etcd registry. The example switches them off; `example-observability` covers metrics with
the Prometheus plugin.

## A patch to the plugin

The last release of `trpc-opentelemetry` is written against the OpenTelemetry SDK v1.16 API, and
this repository is on v1.45, so it does not compile as is. The difference is one: `sdk/metric.Exporter`
became an interface value instead of a pointer to one.

The example uses a fork carrying the six-line fix (`github.com/lvan100/go-opentelemetry`) through a
`replace` in its `go.mod`. The patch touches the two metric exporters and their reader only; trace
export is unchanged. The fork is the dependency this example stays on; the `replace` does not wait
for an upstream release.

The first fetch of the fork through a corporate proxy may answer `504 Gateway Time-out` twice
before succeeding: the proxy is slow reaching GitHub. Retry; afterwards it is cached.

## Layout

- `idl/greet.proto`: the service. Run `./idl/gen.sh` after editing it
- `main.go`: the implementation, with the application's span, and the self-test
- `trpc_go.yaml`: the filters, the plugin and the sampling
- `docker-compose.yml`: Jaeger, with its query and OTLP ports

The self-test reads Jaeger at `jaeger.addr`, `http://127.0.0.1:16686` unless it is set.

## Manual Testing

```bash
cd starter/starter-trpc/examples/tracing
docker-compose up -d          # Jaeger first
go run . -manual
```

Make a few requests from another terminal, then open <http://127.0.0.1:16686>, pick the service
`go-spring.starter-trpc-example-tracing`, and look at a trace: a client span, a server span and
`greet.compose`. The API works too:

```bash
curl 'http://127.0.0.1:16686/api/traces?service=go-spring.starter-trpc-example-tracing&limit=5'
```

Press Ctrl+C to stop the service and run `docker-compose down -v` to stop Jaeger.

## Smoke Test

```bash
./check.sh
```

The script starts a Jaeger; the example makes two calls — one succeeding, one failing — and reads
its trace back, asserting that one trace holds a client span, a server span and the handler's span,
and that the failed call is flagged as an error. Needs docker; skipped gracefully without it. Exit
code 0 means pass.
