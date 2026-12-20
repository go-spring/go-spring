# starter-discovery-etcd Example

Demonstrates etcd service registration and discovery.

## Features

- **Service Registration**: Registers the service to etcd on startup
- **Service Discovery**: Queries registered service keys via etcd API
- **Auto Deregistration**: Deregisters from etcd on process exit

> Requires etcd service running. `check.sh` starts etcd via docker compose.

## Manual Testing

```bash
cd starter-discovery-etcd/examples/basic/docker-compose.yml
go run . -manual
```

Expected output:
```
instances found: ...
```

Start etcd first:
```bash
# Start etcd
docker compose up -d

# Run the example
go run . -manual

# View registered keys
etcdctl get --prefix /go-spring/
```

## Smoke Test

```bash
./check.sh
```

`check.sh` starts etcd via docker compose, runs the example and verifies registration, exit code 0 means pass.
