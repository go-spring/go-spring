# starter-lock-k8s

[English](README.md) | [中文](README_CN.md)

`starter-lock-k8s` provides a **Kubernetes-Lease-backed distributed lock and
leader election** for Go-Spring, with **no external middleware**. It backs
`cloud/lock` with `coordination.k8s.io/Lease` objects — the same mechanism
`kube-controller-manager --leader-elect` and spring-cloud-kubernetes use —
so an in-cluster application elects a leader or guards an exclusive section
using only the control plane it already runs on.

Blank-importing this starter and declaring a `spring.lock.<name>` entry
with `backend=k8s` registers one `lock.Locker` bean (from `cloud/lock`) under that
plain `<name>`. Business
code injects `lock.Locker` / builds a `lock.Election` and never sees this
package; switching to the etcd/consul/redis backend is a blank-import swap
under the shared `spring.lock` prefix.

## Installation

```bash
go get go-spring.org/starter-lock-k8s
```

## Quick Start

### 1. Import the package

```go
import _ "go-spring.org/starter-lock-k8s"
```

### 2. Declare a Locker

```properties
spring.lock.main.backend=k8s
spring.lock.main.namespace=default
# kubeconfig is empty for in-cluster auth; set a path to run out-of-cluster.
# spring.lock.main.kubeconfig=/home/me/.kube/config
```

### 3. Elect a leader

```go
type Worker struct {
    Locker lock.Locker `autowire:""`
}

func (w *Worker) Elect(ctx context.Context) {
    e, err := lock.NewElection(lock.ElectionConfig{
        Locker:    w.Locker,
        Key:       "example-leader",
        OnStartedLeading: func(ctx context.Context) { /* leader-only work */ },
    })
    if err != nil {
        panic(err)
    }
    _ = e.Run(ctx) // blocks; typically a background runner
}
```

Or guard a one-off exclusive section directly:

```go
l, err := w.Locker.Acquire(ctx, "nightly-migration")
if err == nil {
    defer l.Unlock(ctx)
    // exactly one replica runs this
}
```

## Configuration

Bound under `spring.lock.<name>`:

| Key | Default | Description |
| --- | --- | --- |
| `backend` | required | Must be `k8s`; this is how the starter claims the instance. |
| `namespace` | `default` | Namespace the Lease objects live in. |
| `kubeconfig` | (empty) | Path to a kubeconfig; empty uses in-cluster ServiceAccount auth. |
| `key-prefix` | (empty) | Prepended to each lock key to form the Lease name. The result must be a valid DNS-1123 name. |

Lock timing (`TTL`, renew, retry) is not configured here: per-acquire
`lock.Option` values and their defaults carry it; the option set a backend
actually honours differs by backend — see each backend's docs.

## How It Works

- Each `spring.lock.<name>` entry builds one Locker owning a shared clientset,
  created eagerly so a missing ServiceAccount or bad kubeconfig fails at boot.
- `Acquire`/`TryAcquire` map the lock key to a single Lease
  (`<key-prefix><key>`). The acquire-or-renew logic mirrors client-go's leader
  election: create the Lease if absent, take it if expired or already ours,
  otherwise report contention. `Acquire` retries contention every
  `RetryInterval`; `TryAcquire` returns `ok=false` at once.
- A held lock renews its lease in the background; if renewal proves the lease
  was taken over, or the API is unreachable past the lease duration, `Lost()`
  closes so a long critical section can abort.
- `Unlock` clears the Lease's `holderIdentity` so a waiter takes over
  immediately instead of waiting out the lease; it is idempotent.

## RBAC

The ServiceAccount needs `get/create/update` on `coordination.k8s.io/leases` in
its namespace (no `delete` — release clears `holderIdentity`). See
[examples/basic/deploy/rbac.yaml](examples/basic/deploy/rbac.yaml).

## Verifying in a cluster

The unit tests cover the full acquire/contend/renew/release/election logic with
the client-go fake clientset. End-to-end election needs a real cluster:

```bash
kubectl apply -f examples/basic/deploy/rbac.yaml
# build/push an image for examples/basic/ and apply examples/basic/deploy/deployment.yaml (replicas: 3), then:
kubectl logs deploy/lock-k8s-example --all-containers   # exactly one logs "became leader"
kubectl get lease example-leader -o yaml                # holderIdentity is the leader
```

## Log tag

Runtime logs from `cloud/lock` carry the tag `_app_lock_access` (the lock access log — every
acquire, try_acquire and unlock, plus a lease lost while the lock was still in use). Tune them
independently of the main log by binding a logger to the tag:

```properties
logger.lock_access.type=Logger
logger.lock_access.level=WARN
logger.lock_access.tag=_app_lock_access
```

## Design Notes

* **The Lease name is `<key-prefix><key>`, so the lock key itself must be a valid
  DNS-1123 subdomain** — lowercase alphanumerics, `-` and `.` only. The constraint
  applies to the key you pass to `Acquire`, not just to `key-prefix`.
* **Timing is carried per-acquire on `lock.Option`, in whole seconds.** K8s Lease
  durations are integer seconds, so a sub-second TTL is rounded up to 1s; there are
  no timing keys in this starter's config.
* **Holds are independent.** One clientset is shared across every hold, but each held
  lock owns its own renewal ticker and `Lost()` channel, so losing one lease does not
  disturb another.
