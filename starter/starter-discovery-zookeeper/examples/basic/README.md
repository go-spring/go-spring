# starter-discovery-zookeeper Example

Demonstrates ZooKeeper service registration and discovery.

## Features

- **Service Registration**: Registers the service to ZooKeeper on startup
- **Service Discovery**: Queries registered znodes via ZK API
- **Auto Deregistration**: Deregisters from ZK on process exit

> Requires ZooKeeper service running. `check.sh` starts ZooKeeper via docker compose.

## Manual Testing

Start ZooKeeper first:
```bash
# Start ZooKeeper
docker compose up -d

# Run the example
cd starter/starter-discovery-zookeeper/examples/basic
go run . -manual
```

When it starts, the example prints the manual-mode banner and keeps running. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts ZooKeeper via docker compose, runs the example and verifies registration, exit code 0 means pass.