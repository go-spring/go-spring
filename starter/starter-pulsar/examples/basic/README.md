# starter-pulsar Example

Demonstrates Apache Pulsar messaging client.

## Features

- **Message publishing**: Sends messages to a Pulsar topic
- **Message consumption**: Subscribes to a topic and receives messages
- **Message acknowledgment**: Acknowledges (ack) after consumption

> Requires Pulsar service running. `check.sh` starts Pulsar via docker compose.

## Manual Testing

Start Pulsar first:
```bash
# Start Pulsar
docker compose up -d

# Wait for Pulsar to be ready
sleep 15

# Run example
cd starter/starter-pulsar/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Pulsar via docker compose, runs the example and verifies messages, exit code 0 means pass.
