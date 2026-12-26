# starter-iotdb governance example

[English](README.md) | [中文](README_CN.md)

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running IoTDB client:

- `conf/timeoutretry.properties` — timeout/retry: the IoTDB client library
  ignores context cancellation and has no read deadline, so the local proxy
  stalls the query and aborts the exchange after its delay. The caller receives
  the transport error verbatim while the governance layer classifies the expired
  budget as `call_timeout` in the access log (which `check.sh` asserts); under a
  generous budget the delayed query succeeds.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next call fast-fails with `chain.ErrCircuitOpen`; pushing a
  new rule resets the breaker table.
- `conf/ratelimit.properties` — rate limit: a tight rule pushed while running
  turns part of a burst away with `chain.ErrRateLimited`.

IoTDB SQL has no sleep statement, so the example runs a local TCP proxy in front
of the DataNode; the smoke enables its delay for the timeout/breaker checks.
Rules are keyed on `iotdb:127.0.0.1:16667`, the client's configured service
label.

> Requires a running IoTDB service. `check.sh` starts IoTDB via docker compose
> under the unique `gs-iotdb-governance` project.

## Run

```bash
./check.sh
```
