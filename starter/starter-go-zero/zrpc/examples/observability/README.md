# starter-go-zero/zrpc Observability Example

[English](README.md) | [中文](README_CN.md)

Shows go-zero's two built-in agents on a zrpc server, configured only by the
native `conf/greet.yaml`:

- the Prometheus middleware counts calls by method, status and caller, and the
  prometheus agent serves them on its own port;
- the trace middleware opens client and server spans, and the file batcher
  writes them as JSON, so no collector is needed.

The `Server` bean only prepares the span file's directory, removes the
previous run's file and registers the service. The agents and the middleware
switches are native configuration:

```yaml
Middlewares:
  Trace: true
  Prometheus: true

Prometheus:
  Host: 127.0.0.1
  Port: 9103
  Path: /metrics

Telemetry:
  Name: greet-observability-rpc
  Endpoint: traces/traces.json
  Batcher: file
  Sampler: 1.0
```

## What the self-test asserts

- successful and refused calls are counted on both sides with both status
  codes;
- one trace holds a client span and a server span, and the refused call is
  flagged as an error.

Everything is local; no collector is needed.

## Smoke test

```bash
./check.sh
```
