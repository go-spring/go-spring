# starter-config-k8s Example

Kubernetes ConfigMap config loading with starter-config-k8s.

## Features

- **ConfigMap loading**: Read config from K8s ConfigMap
- **Hot reload**: Watch ConfigMap changes and refresh dynamically

> Note: reading and watching a real ConfigMap needs a Kubernetes cluster. By
> default the example speaks to a built-in mock API (`conf/kubeconfig`, served
> by `k8smock.go`), so it runs without a cluster; in a cluster deployment set
> `K8S_KUBECONFIG` to empty to use ServiceAccount auth.

## How the pool follows dynamic config

The pool has no refresh logic of its own: every connection is stamped with the `PoolConfig` it was dialed with, and `Get`/`Put` close a connection that is older than `pool.max-conn-age` or whose stamp differs from the current `gs.Dync` value. See the [starter-config-file example](../../starter-config-file/examples/basic/conf/app.properties/README.md) for the full walkthrough; `pool.go` here is a byte-identical copy of it.

## Manual Testing

```bash
cd starter/starter-config-k8s/examples/basic
go run . -manual
```

Run locally against the built-in mock API, or inside a K8s cluster for a real
ConfigMap and its hot reload (see `deploy/`).

The service keeps running. Press `Ctrl+C` to stop.

In a cluster, edit the ConfigMap from another terminal and watch the pool config print:

```bash
kubectl edit configmap app-config      # or: kubectl patch configmap app-config ...
# prints: pool config: {MaxIdle:8 MaxConnAge:30s} -> {MaxIdle:2 MaxConnAge:1h0m0s}
```

## Smoke Test

```bash
./check.sh
```

`check.sh` boots the example; it reads the ConfigMap from the built-in mock API,
dials and reuses one connection under the parsed config, and self-terminates;
exit code 0 means pass.