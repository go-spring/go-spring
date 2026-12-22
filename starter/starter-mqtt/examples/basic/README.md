# starter-mqtt Example

Run this example to test the MQTT client with `starter-mqtt`.

## Features

- **Connection Status**: Verify MQTT broker connection health
- **Message Publishing**: Publish messages to MQTT topics
- **Message Subscription**: Subscribe to topics and receive messages

> Requires MQTT Broker running. `check.sh` starts Mosquitto via docker compose.

## Manual Testing

Start MQTT Broker first:
```bash
# Start Mosquitto
docker compose up -d

# Run example (manual mode, keep running)
cd starter/starter-mqtt/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. While it runs, `curl http://127.0.0.1:9370/readyz` checks readiness. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

Press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Mosquitto via docker compose, runs the example and verifies messages, exit code 0 means pass.
