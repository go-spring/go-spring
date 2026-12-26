# starter-tdengine governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running TDengine client:

- `conf/timeoutretry.properties` — timeout: taosWS ignores context
  cancellation, so a slow exchange is bounded by the DSN `readTimeout` rather
  than aborted by the governance budget. The governance layer still classifies
  the expired-budget call as `call_timeout` in the access log (which `check.sh`
  asserts); the Go caller receives the driver's raw read-timeout error because
  `chain.Run` returns the call error verbatim.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next call fast-fails with `chain.ErrCircuitOpen`; pushing a
  new rule resets the breaker table.
- `conf/ratelimit.properties` — rate limit: a tight rule pushed while running
  turns part of a burst away with `chain.ErrRateLimited`.

TDengine SQL has no sleep function, so the example runs a local TCP proxy in
front of taosAdapter; the smoke enables its delay for the timeout/breaker
checks. Rules are keyed on `tdengine:127.0.0.1:16041`, the client's configured
service label.

> Requires a running TDengine service. `check.sh` starts TDengine via docker
> compose under the unique `gs-tdengine-governance` project.

## Run

```bash
./check.sh
```
