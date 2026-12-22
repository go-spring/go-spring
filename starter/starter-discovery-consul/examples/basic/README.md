# starter-discovery-consul Example

Demonstrates Consul service registration and discovery.

## Features

- **Service Registration**: Registers the service to the Consul catalog on startup
- **Service Discovery**: Queries registered service instances via Consul API
- **Health Check**: Consul periodically checks service health status

> Requires Consul service running. `check.sh` starts Consul via docker compose.

## Manual Testing

Start Consul first:
```bash
# Start Consul
docker compose up -d

# Run the example
cd starter/starter-discovery-consul/examples/basic
go run . -manual

# View registered services
curl http://127.0.0.1:8500/v1/catalog/service/go-spring
```

When it starts, the example prints the manual-mode banner and keeps running. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Consul via docker compose, runs the example and verifies registration, exit code 0 means pass.
