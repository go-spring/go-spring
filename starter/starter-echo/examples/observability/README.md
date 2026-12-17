# starter-echo Example

[English](README.md) | [中文](README_CN.md)

One instance instrumented with OpenTelemetry. Observability is **configured once**, in
`spring.observability`: `starter-otel` builds the tracer and meter providers and installs them
as the OpenTelemetry process globals, and `starter-actuator` serves the Prometheus `/metrics`
scrape endpoint on its management port. The application's own line is the HTTP instrumentation —
one `otelhttp` middleware on the engine, which reads those globals. No collector or docker is
needed: traces go to stdout and metrics are scraped in the process.

## Verification

`check.sh` runs the example in-process and the example asserts both signals from the outside.
It sends a W3C `traceparent` and requires the response to carry one with the same trace id and a
new span id (the server continued the caller's trace with a child span); it then makes more
requests and requires the `/metrics` text on the ops port to count them under the route label.
`check.sh` requires the `SMOKE OK` marker, then requires the exported server spans in the
output — four, the first with the caller's trace as its parent — and confirms both ports were
released.

## Features

- **Trace propagation**: an inbound `traceparent` is read by the `w3c` propagator; the
  `traceparentResponse` middleware injects the server span's context onto the response
- **Spans to stdout**: one JSON span per line, `{"Name":"GET /api/greet",...}`, exported by
  `spring.observability.trace.exporter=stdout`
- **Prometheus metrics**: `http_server_request_duration_seconds_count{http_route="/api/greet",...}`
  on the actuator port; `metrics.port=0` means there is no second metrics server
- **Route on every signal**: `otelhttp.WithRouteTag` names the route on the span and the metric

## Why the engine, not each route

`otelhttp.NewMiddleware` returns a standard `func(http.Handler) http.Handler`, which
`echo.WrapMiddleware` turns into an echo middleware. On echo the writer it wraps **is** the one
the handler writes through: echo's `Response` sits on top of it and reports the status and the
bytes to it, so the recorded status code and body size are the real ones. One middleware on the
engine therefore instruments every route, present and future:

```go
e.Use(echo.WrapMiddleware(otelhttp.NewMiddleware(operation,
	otelhttp.WithSpanNameFormatter(spanName))), traceparentResponse)

e.GET(route, echo.WrapHandler(otelhttp.WithRouteTag(route, http.HandlerFunc(greet))))
```

Two things stay explicit. The middleware runs before echo has routed the request, so the route
pattern is not known there: `spanName` names the span `"<method> <path>"`, and
`WithRouteTag` on the route supplies the `http.route` attribute. And this version of `otelhttp`
does not put the span context on the response, so `traceparentResponse` — which runs inside the
span — does it with the global propagator.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false
spring.echo.api.addr=127.0.0.1:8042
spring.echo.api.driver=api

spring.observability.enable=true
spring.observability.service-name=echo-observability-example

spring.observability.trace.exporter=stdout
spring.observability.trace.sampler-ratio=1.0

spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics

spring.actuator.addr=127.0.0.1:9984
```

Every key lives under `spring.observability` and `spring.actuator`; the starter has no
observability keys of its own. The HTTP middleware is the application's line of code.

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-echo/examples/observability
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i -H 'traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01' \
  http://127.0.0.1:8042/api/greet
# -> 200, a traceparent header with the same trace id and a new span id

curl -s http://127.0.0.1:9984/metrics | grep http_server_request_duration_seconds_count
# -> ...http_route="/api/greet"... with a count of the requests made so far
```

The exported spans are in terminal 1's output: one `{"Name":"GET /api/greet",...}` JSON line per
request. Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
propagation and the metric with `gs.RunSmoke` and prints `SMOKE OK`; `check.sh` requires that
marker, then requires the exported server spans in the output — the app cannot read its own
stdout — and verifies that ports 8042 and 9984 no longer accept connections after the graceful
exit. Exit code 0 means pass. No external service is needed.
