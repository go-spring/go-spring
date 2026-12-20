# starter-config-k8s Example

Kubernetes ConfigMap config loading with starter-config-k8s.

## Features

- **ConfigMap loading**: Read config from K8s ConfigMap
- **Hot reload**: Watch ConfigMap changes and refresh dynamically

> Note: reading and watching a real ConfigMap needs a Kubernetes cluster. Without
> one the example still boots and self-terminates (the import is `optional:`).

## How the pool follows dynamic config

The pool has no refresh logic of its own: every connection is stamped with the `PoolConfig` it was dialed with, and `Get`/`Put` close a connection that is older than `pool.max-conn-age` or whose stamp differs from the current `gs.Dync` value. See the [starter-config-file example](../../starter-config-file/examples/basic/conf/app.properties/README.md) for the full walkthrough; `pool.go` here is a byte-identical copy of it.

## Manual Testing

```bash
cd starter-config-k8s/examples/basic/conf/app.properties
go run . -manual
```

Must be run inside a K8s cluster (see `deploy/`). Running directly on a local
machine prints a message and exits normally.

The service keeps running. Press `Ctrl+C` to stop.

In another terminal, edit the ConfigMap and watch the pool config print:

```bash
kubectl edit configmap app-config      # or: kubectl patch configmap app-config ...
# prints: pool config: {MaxIdle:8 MaxConnAge:30s} -> {MaxIdle:2 MaxConnAge:1h0m0s}
```

## Smoke Test

```bash
./check.sh
```

`check.sh` boots the example; outside a cluster the read is skipped, the pool
runs on its default config, dials and reuses one connection, and the example
self-terminates, exit code 0 means pass.