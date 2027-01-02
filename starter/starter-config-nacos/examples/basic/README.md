# starter-config-nacos Example

Nacos config management with starter-config-nacos.

## Features

- **Config loading**: Read config from Nacos data-id
- **Config hot reload**: Publish new config through the Nacos SDK (gRPC); the app picks up changes in real time
- **Dync dynamic binding**: Bind config via `Dync[T]`; refreshes automatically
- **Connection pool**: The whole `pool.*` subtree is one `gs.Dync[PoolConfig]`; connections expire by age and are retired once their config snapshot goes stale (see `pool.go`)

> Requires a running Nacos service. `check.sh` starts Nacos via docker compose.
>
> **Nacos 3.2+**: the v1 HTTP API (`/nacos/v1/...`) was removed. The example
> itself publishes through the SDK (gRPC) and works on 2.x and 3.x; the manual
> `curl` command below is for Nacos 2.x. On 3.x use the Nacos console or the SDK.
>
> **Polaris** (Nacos protocol compatible): the same provider/config works
> unchanged. Run the smoke against Polaris with
> `NACOS_IMAGE=polarismesh/polaris-server:v1.19.0-alpha.0-main bash check.sh`;
> Polaris must expose 8848 + 9848 (its OpenAPI on 8090 is used for readiness).

## How the pool follows dynamic config

The pool has no refresh logic of its own: every connection is stamped with the `PoolConfig` it was dialed with, and `Get`/`Put` close a connection that is older than `pool.max-conn-age` or whose stamp differs from the current `gs.Dync` value. See the [starter-config-file example](../../starter-config-file/examples/basic/conf/app.properties/README.md) for the full walkthrough; `pool.go` and `poolflow.go` here are byte-identical copies of it.

## Manual Testing

```bash
cd starter/starter-config-nacos/examples/basic
go run . -manual
```

Nacos must be running first:
```bash
# Start Nacos
docker compose up -d

# Run example (manual mode, keeps running)
go run . -manual
```

The service keeps running. Press `Ctrl+C` to stop.

In another terminal, publish a new value and watch it print:

```bash
curl -fsS -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=gs-config-demo&group=DEFAULT_GROUP&content=pool.max-idle%3D2%0Apool.max-conn-age%3D1h'
# prints: pool config: {MaxIdle:4 MaxConnAge:2s} -> {MaxIdle:4 MaxConnAge:1h0m0s}
```

Without `-manual` the example publishes a config, lets a connection exceed `pool.max-conn-age` and asserts it is closed and replaced, publishes a new config and asserts the connection dialed under the old one is retired while the new one carries the new config, prints `pool self-test passed`, and exits:

```bash
go run .
```

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Nacos via docker compose, runs the example and verifies config
refresh, then runs the shared `contrib/conformance/config/check.sh nacos` for
last-good, delete fallback, restart reconnect, CLI/env precedence, and
required-missing startup failure. Exit code 0 means pass.
