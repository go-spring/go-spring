# starter-http-client observability example

Shows the observability signals a declarative HTTP client produces with no
application-side instrumentation:

- **Trace propagation** — a client span is started and the starter's otelhttp
  transport injects a W3C `traceparent`; the in-process backend echoes it back
  and the smoke asserts the same trace id appears on both ends.
- **Actuator + OTel** — importing `starter-actuator` and `starter-otel` wires
  `/health` and `/readyz` probes plus runtime metrics on `/metrics`, and the
  emitters write the client span and access log to stdout.

## Run

```bash
./check.sh
```

No docker is required: the backend runs in-process.
