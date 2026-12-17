# starter-goframe/http Observability

[English](README.md) | [中文](README_CN.md)

ghttp records request metrics and starts a server span whenever a global
observability provider is installed. The starter adds no switches: the
application installs the providers.

## What it teaches

**1. Metrics need a global provider.** `gmetric` is disabled until
`otelmetric.NewProvider(...).SetAsGlobal()` runs; that call also re-initializes
the metrics ghttp created at package init. A Prometheus reader then serves
`/metrics`.

**2. Tracing is already inside ghttp.** `ghttp.NewServer` installs a tracing
middleware that uses `otel.GetTracerProvider()`. The default provider exports
nothing; installing an SDK provider with a stdout exporter makes every request
emit a span.

**3. The self-test reads both back offline.** It sends three `/hello` requests,
scrapes `http_server_request_total` for the route, and finds the `/hello`
server span in the exporter output.

**4. The config-driven path is `starter-otel`.** Hand-writing the providers is
what this example is about; an application that only wants the same automatic
instrumentation blank-imports `starter-otel` and sets
`spring.observability.trace.exporter=stdout` (metrics: `exporter=none`) — ghttp
reads whatever provider is global, so no code changes.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-http.obs.addr=127.0.0.1:18084
spring.goframe-http.obs.driver=api
spring.goframe-http.obs.name=goframe-http-obs
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
curl http://127.0.0.1:18084/hello
curl http://127.0.0.1:18084/metrics | grep http_server_request_total
```

The span appears on stdout as JSON.

## Smoke test

```bash
./check.sh
```

The example self-asserts the scraped metric and the exported span, prints
`SMOKE OK`, and the script checks the marker plus a graceful SIGTERM stop.
Everything is local; no collector is needed.
