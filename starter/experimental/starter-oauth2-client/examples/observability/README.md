# starter-oauth2-client observability example

Shows the observability signals an OAuth2 client produces with no
application-side instrumentation:

- **Traces** — an outbound call through `HTTPClient()` runs under the
  resilience/observe executor and the client's `otelhttp` transport, so a
  client span is exported to stdout; the access log line is written by the
  same outbound executor.
- **Actuator + OTel** — importing `starter-actuator` and `starter-otel` wires
  `/health` and `/readyz` probes plus runtime metrics on `/metrics`
  (`go_goroutine_count`), without any application-side instrumentation.

The example starts an in-process authorization server (:9411) and protected
resource (:9412), so no external identity provider or docker is required.

Sibling examples: `../basic` (minimal client usage) and `../governance`
(timeout/retry and breaker hot reload).

## Run

```bash
./check.sh
```

The smoke asserts the protected call succeeds, actuator probes answer UP,
metrics are exposed and a span is written to stdout.
