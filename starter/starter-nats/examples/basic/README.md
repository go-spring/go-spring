# starter-nats Example

Demonstrates NATS messaging client.

## Features

- **Connection Health**: Verify NATS connection health status
- **Multi-Connection Isolation**: Two independent connections, main and work
- **Message Publish/Subscribe**: Publish and subscribe to messages via NATS

> Requires NATS service running. `check.sh` starts NATS via docker compose.

## Manual Testing

Start NATS first:
```bash
# Start NATS
docker compose up -d

# Run example (manual mode, keep running)
cd starter/starter-nats/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

The service keeps running. Press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts NATS via docker compose, runs the example and verifies messages, exit code 0 means pass.
