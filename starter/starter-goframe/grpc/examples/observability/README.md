# starter-goframe/gRPC Observability

[English](README.md) | [中文](README_CN.md)

grpcx installs its tracing interceptors on every server, but they export nothing
until a global OpenTelemetry provider is installed. The starter adds no switch.

## What it teaches

**1. The interceptors are already there.** `grpcx.Server.New` chains
`UnaryTracing` and `StreamTracing`; they start a server span per call using
`otel.GetTracerProvider()`.

**2. Installing a provider is the only step.** The example installs an SDK
provider with a stdout exporter and a `WithSyncer` processor, so each span is
exported when it ends.

**3. The self-test reads the span back offline.** It makes a successful call and
a failing one, then asserts the exporter output contains the
`example.v1.Greeter/Greet` span marked `SpanKind: 2` (server).

**4. The config-driven path is `starter-otel`.** Hand-writing the provider is
what this example is about; an application that only wants the same automatic
tracing blank-imports `starter-otel` and sets
`spring.observability.trace.exporter=stdout` — grpcx reads whatever provider is
global, so no code changes.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-grpc.api.addr=127.0.0.1:18091
spring.goframe-grpc.api.driver=api
spring.goframe-grpc.api.name=goframe-grpc-observability
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
grpcurl -plaintext -d '{"value":"world"}' \
  127.0.0.1:18091 example.v1.Greeter/Greet
```

The span appears on stdout as JSON.

## Smoke test

```bash
./check.sh
```

The example self-asserts the exported server span, prints `SMOKE OK`, and the
script checks the marker plus a graceful SIGTERM stop. Everything is local; no
collector is needed.
