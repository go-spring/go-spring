# starter-discovery-k8s

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 2** — Unit-tested with a fake clientset; the examples/basic/wiring_test.go skips without a cluster. See the [control-plane support matrix](../SUPPORT.md).


`starter-discovery-k8s` provides **Kubernetes-native client-side service
discovery** for Go-Spring. The platform registers every Pod behind a Service
in-cluster, so an application discovers peers through that capability instead of
standing up a second discovery center (Nacos/Consul).

Blank-importing this starter and declaring a `spring.discovery.<name>` entry with
`backend=k8s` provides a `discovery.Discovery` backend bean (from `cloud/discovery`) named
`<name>` — the bare instance name, the same entry-to-bean rule as the other discovery
backends. Any client starter that supports discovery — Redis, GORM, ... — resolves a
Kubernetes **Service name** to live Pod endpoints by setting its `discovery` field. This starter does
**client-side discovery only**; it contributes no write side (the platform
registers Pods).

## Two modes

| Mode | Mechanism | Dependencies | RBAC | Trade-off |
| --- | --- | --- | --- | --- |
| `dns` (default) | Headless Service DNS SRV/A records via `net.Resolver` | none | none | Zero-permission and simple, but change detection is bounded by DNS TTL + `refresh-interval`, and there is no per-endpoint metadata. |
| `endpointslice` | client-go informer on `discovery.k8s.io/v1` EndpointSlices | client-go | `get/list/watch endpointslices` | Real-time (fires on scale up/down) and carries Pod metadata (zone, ready state); needs a Kubernetes client and RBAC. |

## Installation

```bash
go get go-spring.org/starter-discovery-k8s
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-discovery-k8s"
```

### 2. Declare a backend

DNS mode against a headless Service, using an SRV query on the named port:

```properties
spring.discovery.main.backend=k8s
spring.discovery.main.mode=dns
spring.discovery.main.namespace=default
spring.discovery.main.port-name=grpc
spring.discovery.main.cluster-domain=cluster.local
spring.discovery.main.refresh-interval=5s
```

EndpointSlice mode (real-time; requires RBAC — see [examples/basic/wiring_test.go/deploy/rbac.yaml](examples/basic/wiring_test.go/deploy/rbac.yaml)):

```properties
spring.discovery.main.backend=k8s
spring.discovery.main.mode=endpointslice
spring.discovery.main.namespace=default
spring.discovery.main.port-name=grpc
# kubeconfig is empty for in-cluster auth; set a path to run out-of-cluster.
```

### 3. Consume it from a client

The entry above declares the bean `main`, which is what a client
references. For examples/basic/wiring_test.go a Redis client resolves its address through it:

```properties
spring.redis.cache.backend=redigo
spring.redis.cache.service-name=my-redis   # the Kubernetes Service name
spring.redis.cache.discovery=main       # this backend
```

The Redis client now dials a live Pod of the `my-redis` Service, refreshed as
Pods come and go. See [examples/basic/wiring_test.go/main.go](examples/basic/wiring_test.go/main.go) for resolving a
Service directly through the injected backend bean.

Do **not** set `spring.registration.service-name` / `.addr` expecting this backend
to register the instance: it contributes no write side, and with no write-side
backend configured the discovery core fails startup rather than silently
publishing nothing.

## Configuration

Bound under `spring.discovery.<name>`; `backend` selects this starter:

| Key | Default | Applies to | Description |
| --- | --- | --- | --- |
| `backend` | (required) | both | Must be `k8s`. |
| `mode` | `dns` | both | `dns` or `endpointslice`. |
| `namespace` | `default` | both | Namespace of the target Service. |
| `port-name` | (empty) | both | Named port to select. In `dns` mode a non-empty value triggers an SRV query; empty falls back to an A query with `port`. |
| `port` | `0` | both | Numeric port used when `port-name` is empty (required for `dns` A-record mode). |
| `cluster-domain` | `cluster.local` | dns | Cluster DNS suffix used to build the Service FQDN. |
| `refresh-interval` | `10s` | dns | How often the DNS watcher re-resolves to detect changes. |
| `kubeconfig` | (empty) | endpointslice | Path to a kubeconfig; empty uses in-cluster ServiceAccount auth. |
| `resync-period` | `0` | endpointslice | Informer resync period; `0` is event-driven only. |

## How It Works

- The entry-to-bean mapping is declared during the container's bean-registration
  phase, before any client constructor runs — so a Redis/GORM client naming
  `<name>` in its config resolves to a bean the container already knows
  about. The backend itself is built at injection time, so an uncited entry
  costs nothing.
- **DNS mode** resolves `<service>.<namespace>.svc.<cluster-domain>`. With
  `port-name` set it issues an SRV query (`_<port-name>._tcp.<fqdn>`) for
  address+port; otherwise an A query paired with `port`. The watcher polls on
  `refresh-interval` and emits a snapshot only when the endpoint set changes.
- **EndpointSlice mode** runs a client-go shared informer scoped to the
  Service's EndpointSlices (label `kubernetes.io/service-name=<service>`). Each
  add/update/delete recomputes the snapshot from the informer cache. Endpoints
  carry `Healthy` from the slice's `Ready` condition and `zone` metadata.
- On shutdown the backend bean's destructor closes the backend; only
  informer-backed backends hold resources to release.

### Log tag

Runtime logs from this module carry the tag `_app_discovery_k8s` (k8s discovery). Tune them independently of the
main log by binding a logger to the tag:

```properties
logger.discovery_k8s.type=Logger
logger.discovery_k8s.level=WARN
logger.discovery_k8s.tag=_app_discovery_k8s
```

## Verifying in a cluster

The unit tests cover both modes with a fake resolver and the client-go fake
clientset. Full end-to-end verification needs a real cluster:

```bash
kubectl apply -f examples/basic/wiring_test.go/deploy/demo-service.yaml   # target Deployment + headless Service
kubectl apply -f examples/basic/wiring_test.go/deploy/rbac.yaml           # only for endpointslice mode
# build/push an image for examples/basic/wiring_test.go/ and apply examples/basic/wiring_test.go/deploy/consumer.yaml, then:
kubectl logs deploy/discovery-k8s-example            # prints the resolved Pod endpoints
kubectl scale deploy/demo --replicas=4              # candidate pool updates live
```

## Design Notes

* **One name, one bean.** One name under `spring.discovery` is a single entry,
  whatever its `backend`, so it yields exactly one bean `<name>`; a duplicate
  bean name is still rejected by the container rather than silently
  overwriting one another.
* **DNS mode needs port information to resolve.** SRV mode requires
  `port-name`; A-record mode requires `port`. Setting neither is rejected at
  validation — there is no default port.
* **This backend is read-only.** It never publishes the process, so the
  family registration keys (`spring.registration.service-name` / `.addr`) are inert
  here; configuring them with only k8s entries present fails startup at the
  discovery core ("no discovery center is configured") — a deliberate loud
  signal, not a silent no-op.
* **The entry mapping is eager, the backend is lazy.** The `<name>` name is
  registered during the container's bean-registration phase (so a client can
  cite it in config), but the backend is only constructed when something injects
  it — an uncited entry costs nothing.
