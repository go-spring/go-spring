# starter-hertz Example

[English](README.md) | [中文](README_CN.md)

One instance instrumented with OpenTelemetry. Observability is **configured once**, in
`spring.observability`: `starter-otel` builds the tracer and meter providers and installs them
as the OpenTelemetry process globals, and `starter-actuator` serves the Prometheus `/metrics`
scrape endpoint on its management port. The application's own line is the HTTP instrumentation.
Hertz is not a net/http server, but its `adaptor.HertzHandler` bridges an `http.Handler` onto a
hertz route, so the instrumentation is `otelhttp.NewHandler` wrapped by `adaptor.HertzHandler` —
the same shape gin and echo use. No collector or docker is needed: traces go to stdout and
metrics are scraped in the process.

## Verification

`check.sh` runs the example in-process and the example asserts both signals from the outside.
It sends a W3C `traceparent` and requires the response to carry one with the same trace id and a
new span id (the server continued the caller's trace with a child span); it then makes more
requests and requires the `/metrics` text on the ops port to count them under the route label.
`check.sh` requires a zero exit, then requires the exported server spans in the
output — four, the first with the caller's trace as its parent — and confirms both ports were
released.

## Features

- **Trace propagation**: an inbound `traceparent` is read by otelhttp with the propagator the
  configuration installed; `greet` injects the server span's context onto the response
- **Spans to stdout**: one JSON span per line, `{"Name":"GET /api/greet",...}`, exported by
  `spring.observability.trace.exporter=stdout`
- **Prometheus metrics**: `http_server_request_duration_seconds_count{http_route="/api/greet",...}`
  on the actuator port — the same series an `otelhttp`-instrumented server exposes;
  `metrics.port=0` means there is no second metrics server
- **Route on every signal**: the example sets `http.Request.Pattern` and otelhttp puts that route
  on both the span and the metric

## Instrumenting through the net/http adaptor

`adaptor.HertzHandler` takes an `http.Handler`, so `otelhttp.NewHandler` wraps the route the same
way it does on gin and echo. The adaptor does not set `http.Request.Pattern`, which otelhttp
reads as `http.route`, so the wrapper sets it before tracing starts:

```go
handler := otelhttp.NewHandler(http.HandlerFunc(greet), "GET "+greetRoute)
s.Hertz.GET(greetRoute, adaptor.HertzHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	r.Pattern = greetRoute
	handler.ServeHTTP(w, r)
})))
```

## Configuration

`conf/app.properties`:

```properties
spring.hertz.api.addr=127.0.0.1:8055

spring.observability.enable=true
spring.observability.service-name=hertz-observability-example
spring.observability.trace.exporter=stdout
spring.observability.trace.sampler-ratio=1.0
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics

spring.actuator.addr=127.0.0.1:9985
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/examples/observability
go run . -manual
```

Terminal 2, run verification commands:
```bash
TRACE="00-$(printf '1%.0s' {1..32})-$(printf '1%.0s' {1..16})-01"   # any 32-hex trace id + 16-hex span id
curl -i -H "traceparent: ${TRACE}" http://127.0.0.1:8055/api/greet
# -> 200, a traceparent header with the same trace id and a new span id

curl -s http://127.0.0.1:9985/metrics | grep 'http_server_request_duration_seconds_count'
# -> ...http_route="/api/greet"... with a count of the requests made so far
```

Terminal 1 also prints one JSON span per request.

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `smoke.Run` and prints `SMOKE OK` at the end; `check.sh` requires a
zero exit and the exported spans, then verifies that ports 8055 and 9985 no longer accept
connections after the graceful exit. Exit code 0 means pass. No collector or docker is needed.
