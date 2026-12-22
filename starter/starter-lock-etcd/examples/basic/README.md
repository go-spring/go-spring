# starter-lock-etcd Example

Run this example to test etcd distributed lock with `starter-lock-etcd`.

## Features

- **Lock Acquisition**: Acquire a distributed lock via etcd Lease
- **Lock Contention**: Multiple instances compete for the same lock, only one succeeds
- **Lock Release**: Release the lock after the task completes, or auto-release on TTL expiry

> Requires etcd service running. `check.sh` starts etcd via docker compose.

## Manual Testing

Start etcd first:
```bash
# Start etcd
docker compose up -d

# Run the example (manual mode, keeps running)
cd starter/starter-lock-etcd/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Press `Ctrl+C` to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts etcd via docker compose, runs the example and verifies locking, exit code 0 means pass.
