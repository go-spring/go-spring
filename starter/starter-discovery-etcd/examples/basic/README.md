# starter-discovery-etcd Example

Demonstrates etcd service registration and discovery.

## Features

- **Service Registration**: Registers the service to etcd on startup
- **Service Discovery**: Queries registered service keys via etcd API
- **Auto Deregistration**: Deregisters from etcd on process exit

> Requires etcd service running. `check.sh` starts etcd via docker compose.

## Manual Testing

Start etcd first:
```bash
# Start etcd
docker compose up -d

# Run the example
cd starter/starter-discovery-etcd/examples/basic
go run . -manual

# View registered keys
etcdctl get --prefix /go-spring/
```

When it starts, the example prints the manual-mode banner and keeps running. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts etcd via docker compose, runs the example and verifies registration, exit code 0 means pass.
