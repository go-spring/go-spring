# starter-go-zero/rest Observability Example

[English](README.md) | [中文](README_CN.md)

Shows go-zero's two built-in agents on a REST server, configured only by the
native `conf/api.yaml`:

- the Prometheus middleware counts requests by path, method and code, and the
  prometheus agent serves them on its own port;
- the trace middleware opens a server span per request, and the file batcher
  writes each span as JSON, so no collector is needed.

The starter mirrors none of this as keys; it is go-zero's process-wide
observability, switched on by native configuration.

## Configuration

```yaml
Middlewares:
  Trace: true
  Log: true
  Prometheus: true

Prometheus:
  Host: 127.0.0.1
  Port: 9104
  Path: /metrics

Telemetry:
  Name: greet-observability
  Endpoint: traces/traces.json
  Batcher: file
  Sampler: 1.0
```

The `Server` bean only prepares the span file's directory, removes the
previous run's file and mounts `/greet`; the agents themselves come from the
native configuration.

## What the self-test asserts

- three `GET /greet` calls succeed;
- `http://127.0.0.1:9104/metrics` contains
  `http_server_requests_code_total{...method="GET",path="/greet",code="200"}`;
- the batcher eventually writes a span named `/greet` with a trace id and the
  server span kind.

Everything is local; no collector is needed.

## Smoke test

```bash
./check.sh
```

The example self-asserts the metrics and the span and prints `SMOKE OK`.
