# starter-kafka Example

Run this example to test Kafka message production and consumption with `starter-kafka`.

## Features

- **Message Publishing**: Send messages to a Kafka topic
- **Message Consumption**: Consume messages from a Kafka topic and verify content

> Requires Kafka service running. `check.sh` starts Kafka via docker compose.

## Manual Testing

Start Kafka first:
```bash
# Start Kafka
docker compose up -d

# Wait for Kafka to be ready
sleep 10

# Run the example (manual mode, keeps running)
cd starter/starter-kafka/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Press `Ctrl+C` to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Kafka via docker compose, runs the example and verifies messages, exit code 0 means pass.
