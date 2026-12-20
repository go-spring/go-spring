# starter-config-file Example

Local file config hot reload with starter-config-file, applied to a connection pool.

## Features

- **Config loading**: Read initial values from `conf/app.properties`
- **File watching**: Watch file changes via `Dync[T]`; hot reloads automatically
- **Connection pool**: A pool whose whole `pool.*` config is one `gs.Dync[PoolConfig]`; connections expire by age and are retired when their config snapshot goes stale

## How the pool follows dynamic config

The pool (`pool.go`) has no refresh logic of its own. Its `Cfg` field is a single
`gs.Dync[PoolConfig]`, so one `Value()` call returns a consistent snapshot of every
knob. Every connection remembers the `PoolConfig` it was dialed with, and a connection
is closed instead of reused when either:

- it is older than `pool.max-conn-age` (connection expiry), or
- its snapshot `!=` the current config (config changed since it was dialed).

There is no `OnChanged` listener and no background goroutine: a config refresh simply
makes the next `Get`/`Put` decide differently. Checked-out connections keep serving with
the config they were born with and are closed on return, so old connections drain within
`pool.max-conn-age`.

## Manual Testing

```bash
cd starter-config-file/examples/basic/conf/app.properties
go run . -manual
```

The service keeps running. Press `Ctrl+C` to stop.

In another terminal, rewrite the mounted file and watch it print:

```bash
echo 'pool.max-idle=2' > mount/application.properties
# prints: pool config: {MaxIdle:4 MaxConnAge:2s} -> {MaxIdle:2 MaxConnAge:2s}
```

Without `-manual` the example rewrites the mount itself (the kubelet's atomic
`..data` swap) and asserts, in order: a connection older than `pool.max-conn-age` is
closed and replaced; after the reload the connection dialed under the old config is
closed and the new one carries the new config; a fresh connection is reused. It prints
`pool self-test passed` and exits:

```bash
go run .
```

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for its self-test to complete, exit code 0 means pass.
