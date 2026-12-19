# starter-gin Example

[English](README.md) | [中文](README_CN.md)

One instance instrumented with OpenTelemetry. Observability is **configured once**, in
`spring.observability`: `starter-otel` builds the tracer and meter providers and installs them
as the OpenTelemetry process globals, and `starter-actuator` serves the Prometheus `/metrics`
scrape endpoint on its management port. The application's own line is the HTTP instrumentation —
the route is wrapped in `otelhttp`, which reads those globals. No collector or docker is needed:
traces go to stdout and metrics are scraped in the process.

## Verification

`check.sh` runs the example in-process and the example asserts both signals from the outside.
It sends a W3C `traceparent` and requires the response to carry one with the same trace id and a
new span id (the server continued the caller's trace with a child span); it then makes more
requests and requires the `/metrics` text on the ops port to count them under the route label.
`check.sh` requires the `SMOKE OK` marker, then requires the exported server spans in the
output — four, the first with the caller's trace as its parent — and confirms both ports were
released.

## Features

- **Trace propagation**: an inbound `traceparent` is read by the `w3c` propagator; the handler
  injects the server span's context onto the response
- **Spans to stdout**: one JSON span per line, `{"Name":"GET /api/greet",...}`, exported by
  `spring.observability.trace.exporter=stdout`
- **Prometheus metrics**: `http_server_request_duration_seconds_count{http_route="/api/greet",...}`
  on the actuator port; `metrics.port=0` means there is no second metrics server
- **Route on every signal**: the wrapper sets `http.Request.Pattern` before `otelhttp` starts,
  so `http.route` appears on spans and metrics

## Why the route is wrapped, not the engine

`otelhttp.NewMiddleware` has gin's middleware signature, but the response writer it wraps never
reaches `c.Writer`, so the status code and body size it records would not be the real ones.
Wrapping the route handler instead hands `otelhttp` the writer gin actually writes through:

```go
handler := otelhttp.NewHandler(http.HandlerFunc(greet), "GET "+greetRoute)
s.Engine.GET(greetRoute, gin.WrapH(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	r.Pattern = greetRoute
	handler.ServeHTTP(w, r)
})))
```

This version of `otelhttp` reads `http.route` from `http.Request.Pattern`, which Gin does not
set, hence the wrapper sets it before invoking the instrumented handler.

## Configuration

`conf/app.properties`:

```properties
spring.gin.api.addr=127.0.0.1:8033

spring.observability.enable=true
spring.observability.service-name=gin-observability-example
spring.observability.trace.exporter=stdout
spring.observability.trace.sampler-ratio=1.0
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics

spring.actuator.addr=127.0.0.1:9983
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-gin/examples/observability
go run . -manual
```

Terminal 2, run verification commands:
```bash
TRACE="00-$(printf '1%.0s' {1..32})-$(printf '1%.0s' {1..16})-01"   # any 32-hex trace id + 16-hex span id
curl -i -H "traceparent: ${TRACE}" http://127.0.0.1:8033/api/greet
# -> 200, a traceparent header with the same trace id and a new span id

curl -s http://127.0.0.1:9983/metrics | grep 'http_server_request_duration_seconds_count'
# -> ...http_route="/api/greet"... with a count of the requests made so far
```

Terminal 1 also prints one JSON span per request.

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `smoke.Main` and prints `SMOKE OK` at the end; `check.sh` requires that
marker and the exported spans, then verifies that ports 8033 and 9983 no longer accept
connections after the graceful exit. Exit code 0 means pass. No collector or docker is needed.
