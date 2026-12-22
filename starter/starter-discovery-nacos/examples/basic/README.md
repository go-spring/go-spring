# starter-discovery-nacos Example

Demonstrates Nacos service registration and discovery.

## Features

- **Service Registration**: Registers the service to Nacos on startup
- **Service Discovery**: Queries registered service instances via Nacos Open API
- **Auto Deregistration**: Deregisters from Nacos on process exit

> Requires Nacos service running. `check.sh` starts Nacos via docker compose.
>
> **Nacos 3.2+**: the v1 HTTP API (`/nacos/v1/...`) was removed. The example
> itself uses the SDK (gRPC) and works on 2.x and 3.x; the manual `curl` command
> below is for Nacos 2.x. On 3.x use the Nacos console or the SDK.
>
> **Polaris** (Nacos protocol compatible): the same registration/discovery code
> works unchanged. Run the smoke against Polaris with
> `NACOS_IMAGE=polarismesh/polaris-server:v1.19.0-alpha.0-main bash check.sh`;
> Polaris must expose 8848 + 9848.

## Manual Testing

Start Nacos first:
```bash
# Start Nacos
docker compose up -d

# Run the example
cd starter/starter-discovery-nacos/examples/basic
go run . -manual

# View registered services
curl 'http://127.0.0.1:8848/nacos/v1/ns/instance/list?serviceName=go-spring'
```

When it starts, the example prints the manual-mode banner and keeps running. Without `-manual`, the self-test runs automatically, prints `SMOKE OK` when it passes, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Nacos via docker compose, runs the example and verifies registration, exit code 0 means pass.
