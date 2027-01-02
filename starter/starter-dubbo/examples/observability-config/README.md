# starter-dubbo Observability Example

One Triple call observed two ways, both configured entirely in dubbo-go's native
`conf/dubbogo.yaml`: RPC counters served in the Prometheus format, and spans written by the stdout
OpenTelemetry exporter. The app self-asserts the counters on the metrics endpoint; the smoke script asserts the
flushed span output after the process exits.

[English](README.md) | [中文](README_CN.md)

## Verification

The example asserts dubbo's RPC counters on the Prometheus endpoint after three
successful calls and one refused call, then flushes the trace exporter.
`check.sh` asserts the flushed `Greet` span in the output and that both the
server and the exporter ports were released. No external backend is involved.

## What it teaches

**1. Observability is native configuration.** The starter installs no filter and no exporter.
`spring.dubbo.global.config-file` hands `conf/dubbogo.yaml` to the process-level instance, so the
`metrics:` and `otel.tracing:` blocks are dubbo-go's own keys, and dubbo-go clones the resulting
capabilities into every server it creates. There is no code-level option hook: the file is the one
path.

**2. Enabling metrics adds the filter on both sides.** The metrics filter is appended automatically
to the provider and consumer filter chains when metrics are enabled; in `conf/dubbogo.yaml` this
is the `metrics:` block:

```yaml
metrics:
  enable: true
  protocol: prometheus
  port: 9091
  path: /metrics
  prometheus:
    exporter:
      enabled: true
```

In v3.3.1 the Prometheus exporter is enabled by `prometheus.exporter.enabled: true` (no extra
argument). dubbo-go starts an HTTP server for the exporter and serves `127.0.0.1:9091/metrics`; it binds
`":<port>"`, so the port is exposed on every interface.

**3. The counters are dubbo-go's own RPC metric names.** A call produces labels such as
`application_name`, `interface`, `method`, `group` and `version`:

```
dubbo_provider_requests_total{application_name="greeter-observability",interface="greet.GreetService",method="Greet",...}
dubbo_provider_requests_succeed_total{...}
dubbo_provider_requests_failed_total{...}
dubbo_consumer_requests_total{...}
```

A plain handler error becomes a Triple business error, and the provider and consumer both count it
in `requests_failed_total`. The example asserts the names and the `interface="greet.GreetService"`
label after four calls (three succeeding, one refused).

**4. Enabling tracing adds both trace filters.** With `otel.tracing:` enabled in `conf/dubbogo.yaml`,
dubbo-go appends the server and client trace filters automatically:

```yaml
otel:
  tracing:
    enable: true
    exporter: stdout
    propagator: w3c
    sample-mode: always
```

`exporter: stdout` selects the stdout exporter. `always` mode keeps every call; the default
`ratio` mode samples half of them.

**5. The stdout exporter writes pretty JSON per span.** Each span carries the method as its name
(`"Name": "Greet"`), `rpc.system=apache_dubbo`, `rpc.service=greet.GreetService`,
`rpc.method=Greet`, and a span kind of client or server. The smoke script greps
`"Name": "Greet"`, which is deterministic because the example flushes the exporter before it
returns (see the limitation below).

**6. The client inherits the instance's switches.** The smoke reference is built on the starter's
`*client.Client`, which `Instance.NewClient` derives from the same file, so metrics and tracing are
already enabled and the client spans go to the instance's stdout exporter. No client-level
`SetClientMetrics` / `SetClientOtel` is needed.

## Limitations

- **The trace exporter must be flushed explicitly.** `stdouttrace` uses a batch span processor.
  `smoke.Run` and dubbo-go each install a SIGTERM handler, and which one finishes first is not
  guaranteed, so the example calls `extension.GetTraceShutdownCallback()` at the end of its test
  before printing the success marker. Without that call the span output could race the process
  exit.
- **stdout is not a tracing backend.** It makes the smoke assertion possible offline. For Jaeger,
  Zipkin or OTLP, swap the exporter option and point it at the collector; those paths need a
  running backend.
- **The metrics exporter has no host option.** v3.3.1 binds `":<port>"`; in a real deployment put
  it behind your network policy or serve it on a private interface.
- **One served server per protocol kind.** dubbo-go keys internal health/reflection services by
  protocol kind in a process-global map, so this example serves one `tri` server; different
  protocol kinds can coexist, and the starter README has the full limit.

## Layout

- `idl/greet.proto`: the service
- `main.go`: the handler and the self-test
- `conf/app.properties`: the one server entry plus the native-file pointer
- `conf/dubbogo.yaml`: the metrics and otel tracing blocks

## Configuration

```properties

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.observe.addr=127.0.0.1:20010
spring.dubbo.server.observe.protocol=tri
```

```yaml
dubbo:
  application:
    name: greeter-observability
  metrics:
    enable: true
    protocol: prometheus
    port: 9091
    path: /metrics
    prometheus:
      exporter:
        enabled: true
  otel:
    tracing:
      enable: true
      exporter: stdout
      propagator: w3c
      sample-mode: always
```

## Manual Testing

Terminal 1, start the service and keep it running:

```bash
cd starter/starter-dubbo/examples/observability-config
go run . -manual
```

Terminal 2:

```bash
curl 127.0.0.1:9091/metrics | grep dubbo_      # RPC counters
```

The stdout exporter writes spans when the provider shuts down, so Ctrl+C and watch the first
terminal for the JSON span objects.

## Smoke Test

```bash
./check.sh
```

The example makes three successful calls and one refused call, asserts the provider and consumer
counter names and the interface label on `127.0.0.1:9091/metrics`, flushes the trace exporter,
and prints `SMOKE OK`. `check.sh` requires a zero exit, greps the stdout span name, and verifies
that ports 20010 and 9091 are released after the graceful exit. No external service is needed;
exit code 0 means pass.
