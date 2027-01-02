# starter-otel

[English](README.md) | [中文](README_CN.md)

`starter-otel` is Go-Spring's unified observability core. It defines the single,
framework-level observability configuration (`${spring.observability}`), builds
the shared OpenTelemetry `TracerProvider` / `MeterProvider`, and installs them as
the OTel process globals during startup.

Every instrumented component (gorm, and more to come) reads those globals through
its own OTel plugin, so you **configure observability once here** instead of
adapting each component. Import this starter and the whole chain lights up; leave
it out and the components fall back to OTel's no-op globals — zero overhead, no
errors.

## How It Works

```
component (e.g. gorm plugin)  ──reads──▶  OTel globals (otel.GetTracerProvider/GetMeterProvider)
                                               ▲
starter-otel  ──sets at startup───────────────┘  otel.SetTracerProvider / SetMeterProvider
```

- **Components depend on the OTel API, not on this starter.** The OTel process
  globals decouple them.
- **Enablement is global and implicit.** Importing `starter-otel` installs real
  providers; omitting it leaves the no-op globals in place.
- **Timing is guaranteed.** The starter builds providers eagerly during module setup,
  which runs before any component bean is constructed, so a component always sees
  a live provider when it installs its plugin.

## Installation

```bash
go get go-spring.org/starter-otel
```

## Quick Start

### 1. Import the `starter-otel` Package

```go
import _ "go-spring.org/starter-otel"
```

Import an instrumented component alongside it — that is the entire wiring:

```go
import (
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-gorm-mysql"
)
```

### 2. Configure Observability

Add observability configuration in your project's configuration file, for examples/basic/
exporting both traces and metrics to an OTel Collector over OTLP/gRPC:

```properties
spring.observability.enable=true
spring.observability.service-name=my-service

spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true

spring.observability.metrics.exporter=otlp-grpc
spring.observability.metrics.endpoint=127.0.0.1:4317
spring.observability.metrics.insecure=true
```

That is all. Any instrumented component you import now emits spans and metrics
through these providers.

## Built-in Exporters

`starter-otel` compiles the exporters below; you select one per signal
via the `exporter` key — no extra dependency or code needed.

Trace (`spring.observability.trace.exporter`):

| Value | Backend | Notes |
| --- | --- | --- |
| `otlp-grpc` | OTLP over gRPC | Default. Send to a Collector / OTLP-native backend on `endpoint` (`:4317`). |
| `otlp-http` | OTLP over HTTP | Same as above over HTTP (`:4318`). |
| `stdout` | Standard output | Prints spans as JSON; handy for local debugging. |
| `none` | (disabled) | Builds no `TracerProvider`. |

Metrics (`spring.observability.metrics.exporter`):

| Value | Backend | Notes |
| --- | --- | --- |
| `otlp-grpc` | OTLP over gRPC | Default. Push to a Collector on `endpoint` (`:4317`) every `interval`. |
| `otlp-http` | OTLP over HTTP | Same as above over HTTP (`:4318`). |
| `prometheus` | Prometheus (pull) | Serves a `/metrics` scrape endpoint. On a standalone server on `port`, and — when `starter-actuator` is present — also on its management port (see [Metrics via the Actuator](#metrics-via-the-actuator)). |
| `stdout` | Standard output | Prints metrics as JSON every `interval`. |
| `none` | (disabled) | Builds no `MeterProvider`. |

To reach a backend not listed here, keep `otlp-grpc`/`otlp-http` and let an
OpenTelemetry Collector translate/route to it — see
[Connecting Multiple Backends](#connecting-multiple-backends).

## Configuration Reference

All keys live under `${spring.observability}`.

| Key | Default | Description |
| --- | --- | --- |
| `enable` | `true` | Master switch; when `false` the starter installs nothing. |
| `service-name` | `${spring.application.name:=go-spring-app}` | `service.name` resource attribute; `OTEL_SERVICE_NAME` overrides it. The resource also carries OTel's defaults and `OTEL_RESOURCE_ATTRIBUTES`. |

Trace, under `${spring.observability.trace}`:

| Key | Default | Description |
| --- | --- | --- |
| `enable` | `true` | Enable the shared `TracerProvider`. |
| `exporter` | `otlp-grpc` | `otlp-grpc` \| `otlp-http` \| `stdout` \| `none`. |
| `endpoint` | (empty) | Collector address; empty falls back to the SDK default (localhost:4317/:4318). |
| `insecure` | `true` | Disable TLS for the otlp exporters. |
| `sampler-ratio` | `1.0` | ParentBased ratio sampler (`>=1` always, `(0,1)` by ratio; `<=0` fails at startup, disable tracing with `exporter=none` or `enable=false`). |
| `propagator` | `w3c` | Comma list of registered propagators composed in order. Built-ins: `tracecontext`, `baggage`; `w3c` = both (the default). `none` leaves the global untouched. A company adds its own (e.g. a named-header propagator) via `RegisterPropagator` and names it here: `w3c,<name>`. |

Metrics, under `${spring.observability.metrics}`:

| Key | Default | Description |
| --- | --- | --- |
| `enable` | `true` | Enable the shared `MeterProvider`. |
| `exporter` | `otlp-grpc` | `otlp-grpc` \| `otlp-http` \| `prometheus` \| `stdout` \| `none`. |
| `endpoint` | (empty) | Collector address; empty falls back to the SDK default (localhost:4317/:4318). |
| `insecure` | `true` | Disable TLS for the otlp exporters. |
| `port` | `9464` | Port of the standalone `/metrics` server (prometheus exporter). Set to `0` to skip the standalone server and serve `/metrics` **only** through the actuator management port (see [Metrics via the Actuator](#metrics-via-the-actuator)). |
| `path` | `/metrics` | Path of the prometheus scrape endpoint (used by both the standalone server and the actuator mount). |
| `interval` | `10s` | Push interval for the otlp/stdout readers. |
| `runtime.enable` | `true` | Feed Go runtime metrics (GC, heap, goroutines, GOMAXPROCS) into the same MeterProvider via OTel contrib. |
| `runtime.min-read-mem-stats-interval` | `0` | Cap the `runtime.ReadMemStats` call frequency; `0` keeps the instrumentation default (15s). |

## Metrics via the Actuator

When `starter-actuator` is also imported, the Prometheus exporter's scrape
handler mounts on the actuator management port (`:9370`) as well as — or
instead of — its own standalone server. Operators then scrape a **single port**
for probes *and* metrics.

This works through the zero-dependency `go-spring.org/cloud/actuator/endpoint` seam:
`starter-otel` exports its scrape handler as an `endpoint.Endpoint` bean, and the
actuator mounts every such bean on its management server. Neither starter imports
the other.

```go
import (
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-actuator"
)
```

```properties
# Serve /metrics only through the actuator (no standalone metrics server):
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics
```

```bash
curl http://127.0.0.1:9370/metrics
```

Leaving `port` at a non-zero value keeps both the standalone server and the
actuator mount active. See the actuator README's *Metrics & Kubernetes Scraping*
section for Pod-annotation and `ServiceMonitor` scrape samples.

## Trace ↔ Log Correlation

`starter-otel` installs a trace↔log hook by default during setup: the
`log.FieldsFromContext` seam in `go-spring.org/log` is filled with the canonical
hook that stamps every record with the active span's `trace_id`/`span_id` (when
the context carries no valid span it contributes nothing). The hook is
process-wide, so an application that wants a different correlation strategy
simply assigns its own in `init` — the starter fills the hook only when it is
still nil:

```go
// Optional override; starter-otel installs this canonical hook by default.
func installLogCorrelation() {
	log.FieldsFromContext = func(ctx context.Context) []log.Field {
		sc := trace.SpanContextFromContext(ctx)
		if !sc.IsValid() {
			return nil
		}
		return []log.Field{
			log.String("trace_id", sc.TraceID().String()),
			log.String("span_id", sc.SpanID().String()),
		}
	}
}
```

With the default (or your override) in place, a request's logs join its trace
with no per-call-site code:

```go
log.Info(ctx, tag, "handling request")
// → ...||trace_id=29b84b8a2f4eaa447120bf01282c3930||span_id=bc6627138bf150f7||msg=handling request
```

The hook is a no-op when the context carries no valid span, so uninstrumented
code paths pay nothing. The [examples/basic/](examples/basic/) relies on the default hook.

## Connecting Multiple Backends

Your application always exports to a **single** OTLP endpoint — typically an
OpenTelemetry Collector. Fan-out to multiple backends is the Collector's job, not
the application's:

```
app (starter-otel) ──OTLP──▶ Collector ──┬─▶ Jaeger / Tempo   (traces)
                                          ├─▶ Prometheus       (metrics)
                                          └─▶ Loki / ES        (logs)
```

Adding or swapping a backend only changes the Collector config; your application
code and properties stay untouched. When a backend natively ingests OTLP (e.g.
Jaeger on `:4317`) you may point `endpoint` at it directly; for Prometheus use
`exporter=prometheus` to expose a scrape endpoint on `port`.

## Example

See [examples/basic/](examples/basic/) for a runnable, self-asserting smoke test: importing
`starter-otel` + `starter-actuator` and configuring `${spring.observability}`
once is enough to (1) correlate a request's logs to its trace via `trace_id`
(starter-otel installs the default `log.FieldsFromContext` hook) and (2) serve
otel's Prometheus `/metrics` on the actuator management port — with no
external services (tracing uses the stdout exporter, metrics scrape
in-process).

See [examples/observability-stack/](examples/observability-stack/) for runnable
backend-stack tests (Jaeger + Prometheus + Loki, OTel Collector fan-out, LGTM,
Elasticsearch) driven by one starter-otel app. See the sibling
`examples/observability` under each client starter (e.g.
[starter-gorm-sqlite/examples/observability/](../starter-gorm-sqlite/examples/observability/))
for a focused per-component check of metrics, stdout traces and access logs.

## Graceful Shutdown

The starter registers the providers as process-global stoppers (`gs.RegisterStopper`), so on
shutdown the buffered spans and metrics flush and the exporters close cleanly.

## Design Notes

* **One provider pair per process.** The `TracerProvider` and `MeterProvider`
  are OTel process globals — singletons by design; a second installer (another
  starter doing the same) would race.
* **Shutdown flushes after everything else stops.** The providers are registered
  as process-global stoppers that run only after every server has stopped and
  the container has closed; the final flush context carries no deadline, so the
  last batch waits for export instead of being cut off by a shutdown timeout.
* **A hard kill loses buffered data.** `Shutdown` is the only flush point: on
  SIGKILL / `os.Exit` / a server whose graceful shutdown never returns, traces
  lose up to one BatchSpanProcessor queue (default 2048 spans / 5 s) and metrics
  up to one PeriodicReader interval (default 60 s). The pull-based Prometheus
  exporter keeps no buffer, so it loses nothing.
* **Runtime metrics are an opt-in extra on the same MeterProvider**, so
  `MeterProvider.Shutdown` tears them down too — there is no separate stop hook
  to manage.
