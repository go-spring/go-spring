# starter-config-k8s

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 2** — Unit-tested with a fake clientset; the examples/basic/ skips without a cluster. See the [control-plane support matrix](../SUPPORT.md).


`starter-config-k8s` reads a **Kubernetes ConfigMap or Secret directly through
the API server** as a hot-reloadable configuration source. It complements
[starter-config-file](../starter-config-file): the file starter watches a volume
mount and inherits the kubelet's projection latency (~1 min for Secret
rotation); this starter opens a client-go informer straight onto the object, so
a `kubectl edit configmap` propagates to bound `gs.Dync` fields within seconds
and can target any namespace the ServiceAccount may read.

Blank-importing this starter registers a `k8s` config provider consumed via
`spring.config.import`. This is a **provider-only** starter: there is no injectable
config bean; connection parameters come from the source string.

| Starter | Mechanism | Dependencies | RBAC | When |
| --- | --- | --- | --- | --- |
| `starter-config-file` | Watch a mounted volume (`..data` symlink swap) | none | none | Zero-permission; tolerates kubelet projection latency. |
| `starter-config-k8s` | client-go informer on the ConfigMap/Secret | client-go | `get/list/watch` | Immediate propagation; cross-namespace reach. |

## Installation

```bash
go get go-spring.org/starter-config-k8s
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-config-k8s"
```

### 2. Import config from a ConfigMap/Secret

Declare the import in your configuration file using the provider syntax
`[optional:]k8s:<kind>/<name>?<query>`:

```properties
spring.config.import=k8s:configmap/app-config?namespace=default&key=application.yaml
```

Query parameters:

| Part | Default | Description |
| --- | --- | --- |
| `<kind>` | — | `configmap` or `secret` (required). |
| `<name>` | — | Object name (required). |
| `namespace` | `default` | Object namespace. |
| `key` | (all) | When set, only that one `data` entry is read. |
| `format` | (by extension) | Force a parser (`yaml`/`properties`/`toml`/`json`) for entries without a recognized extension. |
| `kubeconfig` | (empty) | Path to a kubeconfig; empty uses in-cluster auth. |

- `secret/<name>` reads a Secret instead (its `data` is already base64-decoded).
- Add `optional:` (`optional:k8s:configmap/...`) to boot even when the object is
  absent — the read is skipped and bound fields fall back to defaults; a failed
  read (API server unreachable, RBAC forbidden) still fails startup.
- To run out-of-cluster, add `&kubeconfig=/home/me/.kube/config`.

Each `data` entry is parsed as a config document by its key's extension
(`application.yaml` to YAML) and flattened into properties, mirroring the file
starter's directory semantics; entries with an unknown extension and no forced
`format` are skipped (unless selected explicitly via `key`).

### 3. Bind a dynamic field

```go
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}
```

`kubectl edit configmap app-config` (change `demo.message`) updates the bound
field within seconds, no restart.

## RBAC

The ServiceAccount needs `get/list/watch` on the target `configmaps`/`secrets`
in its namespace (`get` for the initial read, `list/watch` for the informer).
See [examples/basic/deploy/rbac.yaml](examples/basic/deploy/rbac.yaml).

## Verifying in a cluster

The unit tests cover parse/read/key-filter/optional-missing and the
informer-driven refresh with the client-go fake clientset. End-to-end
hot-reload needs a real cluster:

```bash
kubectl apply -f examples/basic/deploy/rbac.yaml
kubectl apply -f examples/basic/deploy/configmap.yaml
# build/push an image for examples/basic/ and apply examples/basic/deploy/deployment.yaml, then:
kubectl logs deploy/config-k8s-example      # prints demo.message from the ConfigMap
kubectl edit configmap app-config           # change demo.message; the field hot-reloads
```

## How It Works

- The provider reads the object once at startup, flattens its `data` entries
  into properties, and installs a namespaced, name-scoped informer.
- Every add/update/delete on the object after the informer's initial LIST snapshot
  triggers a full application property refresh, re-running the provider and propagating new values to bound
  `gs.Dync` fields. The refresh reaches the framework through the
  process-level `gs.RefreshProperties(ctx)` facade — no autowired refresher.
- The controller's `Close` — the provider lifecycle hook the runtime calls on
  shutdown — stops every informer and drops the cached clientsets; the next
  `Load` builds fresh informers and a fresh client.

## Design Notes

**A narrow client seam keeps the cluster out of the tests.** The provider takes
a `k8sClient` interface exposing only the `CoreV1` read access it needs, rather
than a `*kubernetes.Clientset` directly. Tests inject the client-go fake
clientset, so parse/read/filter/hot-reload coverage runs with no cluster at
all; `buildClient` resolves the real client from in-cluster config or a
kubeconfig only in production.

**Hand-rolled watchers were rejected in favor of `SharedInformerFactory`.** The
informer already provides resync, connection retries, and event coalescing;
reimplementing those on raw watches would be unwarranted duplication with more
failure modes.

### Log tag

Runtime logs from this module carry the tag `_app_config_k8s` (k8s config source). Tune them independently of the
main log by binding a logger to the tag:

```properties
logger.config_k8s.type=Logger
logger.config_k8s.level=WARN
logger.config_k8s.tag=_app_config_k8s
```

Full reference (per-key semantics, assembly timing, fault drills): [USAGE.md](USAGE.md).
