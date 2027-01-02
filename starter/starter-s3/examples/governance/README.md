# starter-s3 governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running S3 client:

- `conf/timeoutretry.properties` — timeout/retry: a tight timeout makes a slow
  upload time out (`chain.ErrCallTimeout` or `context.DeadlineExceeded`; minio
  honors context cancellation while the body streams); restoring the budget
  lets the upload finish.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next call fast-fails with `chain.ErrCircuitOpen`; pushing a
  new rule resets the breaker table.
- `conf/ratelimit.properties` — rate limit: a tight rule pushed while running
  turns part of a burst away with `chain.ErrRateLimited`.

The slow upload uses a delayed reader so it needs no extra container. The
starter sets `minio.MaxRetry = 1` (process-wide) at assembly, turning off
minio-go's internal request retry, which would otherwise mask governance
rejections; governance owns the retry policy. Rules are keyed on
`s3:127.0.0.1:19000`, the client's configured service label.

> Requires a running MinIO service. `check.sh` starts MinIO via docker compose
> under the unique `gs-s3-governance` project.

## Run

```bash
./check.sh
```
