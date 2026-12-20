# starter-k8s

[English](README.md) | [中文](README_CN.md)

`starter-k8s` is the **shared Kubernetes adapter** used only by the k8s-backed
capability starters — `starter-config-k8s`, `starter-discovery-k8s` and
`starter-lock-k8s`. **Applications do not depend on it directly**; they depend
on the capability starter they need.

It is a *component* starter, not a leaf one:

- it declares **no `init()`** and registers **no bean** — importing it is inert
  (it declares one log tag at package init, which produces no output);
- it owns the ONE definition of the connection block ([`Settings`](config.go))
  and of how a clientset is built from it ([`NewClientset`](client.go)); the
  config-choice step stays internal (`restConfig`), so nobody can bypass the
  single path;
- it also owns the one seam every consumer needs around that client:
  [`UseGoSpringLogging`](client.go), which routes client-go/klog into the gs
  log pipeline under `_rpc_k8s` instead of stderr;
- each capability starter embeds `Settings` anonymously in its own config block
  (the `kubeconfig` key binds flat), calls `NewClientset` from its own
  constructor, and keeps owning — and releasing — its client.

## Connection settings

| Key | Default | Description |
|---|---|---|
| `kubeconfig` | (empty = in-cluster) | Path to a kubeconfig file for runs outside a cluster (local development, tests). Empty selects the in-cluster ServiceAccount config; outside a cluster that path fails at construction. |

Nothing else is configurable here. Credentials, TLS and proxy settings come
from the kubeconfig file or the ServiceAccount, and there is deliberately **no
rate-limit key**: client-go's 5 QPS / 10 burst is ample for this layer's
control-plane call volume (Lease renewals every TTL/3, one list plus a long
watch per informer), so a public tuning key would be contract without a
demonstrated need.

`starter-config-k8s` is the one consumer that does not bind a config block — it
takes `kubeconfig` from its source URL and builds `Settings` directly.

## Boundary: no probe helper, no governance

This adapter answers only "which cluster, and how to build the client".

- **No probe helper.** `NewClientset` reads files and builds the transport but
  does not dial. The first real API call is the reachability check, and unlike a
  health endpoint it also surfaces RBAC errors. A probe would duplicate that
  call and add a startup knob for no extra information.
- **No governance.** These calls target the Kubernetes API itself, not a
  business service, so they have no Service identity for the governance chain
  (retry / rate-limit / breaker / fault injection) to attach to.
- **No instrumentation.** The semantics are only visible in the capability
  layer (config watch, resolve, lease acquire), so observability is emitted
  there as semantic events — not as generic RPC metrics in this layer.

Namespaces, object kinds, lease names and RBAC expectations stay in the
capability that means them.

## Usage (from a capability starter)

```go
import k8sstarter "go-spring.org/starter-k8s"

type Config struct {
	k8sstarter.Settings                                 // kubeconfig (empty = in-cluster)
	Namespace    string `value:"${namespace:=default}"` // capability policy stays local
}

k8sstarter.UseGoSpringLogging()
cli, err := k8sstarter.NewClientset(c.Settings)
if err != nil { return err }                            // bad config fails at startup
```

## For maintainers: adding a k8s-backed capability

1. Embed `Settings` anonymously in the capability config; keep namespaces,
   object kinds, lease names and RBAC expectations in the capability's own
   struct.
2. Call `UseGoSpringLogging` and `NewClientset` from the constructor; the
   capability starter owns the client and its lifecycle.
3. Do not add a startup probe: the first real API call is the reachability and
   RBAC check. If a capability needs one anyway, it is its own call with its own
   timeout — this layer grows none.
4. A new **connection-level** knob (where the kubeconfig comes from, ...) goes
   into `Settings` + `restConfig`, so every k8s capability inherits it; never a
   capability semantic.
5. **Semantic** observability is emitted in the capability layer; this layer
   emits nothing and grows no interceptor.

## Runnable examples

Each capability starter ships an example that runs against a real cluster
(kubeconfig via `KUBECONFIG`, or in-cluster):

- [starter-config-k8s/examples/basic/conf/app.properties](../starter-config-k8s/examples/basic/conf/app.properties)
- [starter-discovery-k8s/examples/basic/go.mod](../starter-discovery-k8s/examples/basic/go.mod)
- [starter-lock-k8s/examples/basic/conf/app.properties](../starter-lock-k8s/examples/basic/conf/app.properties)
