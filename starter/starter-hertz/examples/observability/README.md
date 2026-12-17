# starter-hertz Example

One instance instrumented with OpenTelemetry. Observability is **configured once**, in
`spring.observability`: `starter-otel` builds the tracer and meter providers and installs them
as the OpenTelemetry process globals, and `starter-actuator` serves the Prometheus `/metrics`
scrape endpoint on its management port. The application's own line is the HTTP instrumentation.
Hertz is not a net/http server, so there is no `otelhttp` to wrap the route with: the
instrumentation is written against the OTel API, in about forty lines, and reads those globals.
No collector or docker is needed: traces go to stdout and metrics are scraped in the process.

## Verification

`check.sh` runs the example in-process and the example asserts both signals from the outside.
It sends a W3C `traceparent` and requires the response to carry one with the same trace id and a
new span id (the server continued the caller's trace with a child span); it then makes more
requests and requires the `/metrics` text on the ops port to count them under the route label.
`check.sh` requires the `SMOKE OK` marker, then requires the exported server spans in the
output — four, the first with the caller's trace as its parent — and confirms both ports were
released.

## Features

- **Trace propagation**: an inbound `traceparent` is read by the propagator the configuration
  installed; the middleware injects the server span's context onto the response
- **Spans to stdout**: one JSON span per line, `{"Name":"GET /api/greet",...}`, exported by
  `spring.observability.trace.exporter=stdout`
- **Prometheus metrics**: `http_server_request_duration_seconds_count{http_route="/api/greet",...}`
  on the actuator port — the same series an `otelhttp`-instrumented server exposes;
  `metrics.port=0` means there is no second metrics server
- **Route on every signal**: the middleware names the route on the span and the metric

## Instrumenting a non-net/http server

`otelhttp` wraps an `http.Handler`; a hertz handler takes an `app.RequestContext` instead, so
the four steps of HTTP instrumentation are spelled out by hand. Each reads a process global that
`starter-otel` installed, which is the whole point of configuring observability once:

```go
ctx = prop.Extract(ctx, requestCarrier{c: c}) // 1. continue the caller's trace
ctx, span := tracer.Start(ctx, method+" "+route, ...) // 2. server span, with http.route
prop.Inject(ctx, responseCarrier{c: c})       // 3. return the span on the response
next(ctx, c)                                  // the handler
duration.Record(ctx, time.Since(start).Seconds(), ...) // 4. http.server.request.duration
```

The histogram is created with the name and unit `otelhttp` uses (`http.server.request.duration`,
`s`) and the `http.route` attribute, so the scrape shows the same series on every framework.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8055
spring.hertz.api.driver=api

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
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker and the exported spans, then verifies that ports 8055 and 9985 no longer accept
connections after the graceful exit. Exit code 0 means pass. No collector or docker is needed.
