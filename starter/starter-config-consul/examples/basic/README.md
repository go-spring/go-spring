# starter-config-consul Example

Consul KV config management with starter-config-consul.

## Features

- **Config loading**: Read config items from Consul KV
- **Config hot reload**: Modify KV via Consul API; the app picks up changes in real time
- **Dync dynamic binding**: Bind config via `Dync[T]`; refreshes automatically
- **Connection pool**: The whole `pool.*` subtree is one `gs.Dync[PoolConfig]`; connections expire by age and are retired once their config snapshot goes stale (see `pool.go`)

> Requires a running Consul service. `check.sh` starts Consul via docker compose.

## How the pool follows dynamic config

The pool has no refresh logic of its own: every connection is stamped with the `PoolConfig` it was dialed with, and `Get`/`Put` close a connection that is older than `pool.max-conn-age` or whose stamp differs from the current `gs.Dync` value. See the [starter-config-file example](../../starter-config-file/examples/basic/conf/app.properties/README.md) for the full walkthrough; `pool.go` and `poolflow.go` here are byte-identical copies of it.

## Manual Testing

```bash
cd starter-config-consul/examples/basic/wiring_test.go
go run . -manual
```

Consul must be running first:
```bash
# Start Consul
docker compose up -d

# Run example (manual mode, keeps running)
go run . -manual
```

The service keeps running. Press `Ctrl+C` to stop.

In another terminal, publish a new value and watch it print:

```bash
curl -fsS -X PUT -d $'pool.max-idle=2\npool.max-conn-age=1h' http://127.0.0.1:8500/v1/kv/gs-config-demo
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

`check.sh` starts Consul via docker compose, runs the example and verifies config refresh, exit code 0 means pass.
