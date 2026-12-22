# starter-rabbitmq Example

Demonstrates RabbitMQ messaging client.

## Features

- **Default Exchange**: Publish/consume messages via the default exchange
- **Queue Declaration**: Automatically declares queues
- **Message Acknowledgment**: Auto acks after consuming

> Requires RabbitMQ service running. `check.sh` starts RabbitMQ via docker compose.

## Manual Testing

Start RabbitMQ first:
```bash
# Start RabbitMQ
docker compose up -d

# Wait for RabbitMQ to be ready
sleep 10

# Run the example
cd starter/starter-rabbitmq/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Open `http://127.0.0.1:15672` (guest/guest) in your browser to view the management UI.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts RabbitMQ via docker compose, runs the example and verifies messages, exit code 0 means pass.
