# starter-config-apollo Example

Apollo config management with starter-config-apollo.

## Features

- **Config loading**: Read config from the Apollo namespace
- **Config hot reload**: Publish a new value to the mock; the app picks it up in real time
- **Dync dynamic binding**: Bind config via `Dync[T]`; refreshes automatically
- **Connection pool**: The whole `pool.*` subtree is one `gs.Dync[PoolConfig]`; connections expire by age and are retired once their config snapshot goes stale (see `pool.go`)

> Self-contained: the example starts an in-process mock Apollo service (the meta,
> configfiles, configs and notifications/v2 endpoints agollo drives), so no
> docker and no real Apollo stack are needed.

## How the pool follows dynamic config

The pool has no refresh logic of its own: every connection is stamped with the `PoolConfig` it was dialed with, and `Get`/`Put` close a connection that is older than `pool.max-conn-age` or whose stamp differs from the current `gs.Dync` value. See the [starter-config-file example](../../starter-config-file/examples/basic/conf/app.properties/README.md) for the full walkthrough; `pool.go` and `poolflow.go` here are byte-identical copies of it.

## Manual Testing

```bash
cd starter-config-apollo/examples/basic/conf/app.properties
go run . -manual
```

The mock Apollo service (bound to `127.0.0.1:18080`) starts in-process and the
app keeps running. Press `Ctrl+C` to stop.

In another terminal, publish a new value and watch it print:

```bash
curl -fsS -X POST 'http://127.0.0.1:18080/publish?max-conn-age=1h'
# prints: pool config: {MaxIdle:4 MaxConnAge:2s} -> {MaxIdle:4 MaxConnAge:1h0m0s}
```

Without `-manual` the example publishes a config, lets a connection exceed `pool.max-conn-age` and asserts it is closed and replaced, publishes a new config and asserts the connection dialed under the old one is retired while the new one carries the new config, prints `pool self-test passed`, and exits.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example (it starts the mock itself), which cold-loads the
value, publishes a new one and verifies the refresh, exit code 0 means pass.
