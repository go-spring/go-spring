# starter-lock-consul Example

Run this example to test Consul Session distributed lock with `starter-lock-consul`.

## Features

- **Lock Acquisition**: Acquire a distributed lock via Consul Session
- **Lock Contention**: Multiple instances compete for the same lock, only one succeeds
- **Lock Release**: Release the lock after the task completes

> Requires Consul service running. `check.sh` starts Consul via docker compose.

## Manual Testing

Start Consul first:
```bash
# Start Consul
docker compose up -d

# Run the example (manual mode, keeps running)
cd starter/starter-lock-consul/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Press `Ctrl+C` to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Consul via docker compose, runs the example and verifies locking, exit code 0 means pass.
