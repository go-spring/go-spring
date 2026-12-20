# starter-governance-k8s

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 2** — Unit-tested with a fake clientset; the examples/basic/main.go skips without a cluster. See the [control-plane support matrix](../SUPPORT.md).


Kubernetes ConfigMap as a governance rule source. Each control-plane root owns
one ConfigMap data key and one `source.Source[T]`; a client-go informer
delivers updates, and an invalid document keeps the last good snapshot.

```properties
spring.governance.source.backend=k8s
spring.governance.source.namespace=default
spring.governance.source.app-name=order
```

Each root's locator defaults to `<app-name>-governance/<root>.yaml`
(ConfigMap name / data key); `spring.governance.source.key.<root>` overrides it.
`spring.governance.source.kubeconfig` is empty for in-cluster, or a path for a
local cluster. For a local run, export both `KUBECONFIG` and
`GS_SPRING_GOVERNANCE_SOURCE_KUBECONFIG=$KUBECONFIG` (the `GS_*` form binds the
starter, the plain one is used by the examples/basic/main.go's publisher).

The roots and document types are the fixed governance vocabulary: loadbalance,
timeoutretry, ratelimit, circuitbreaker, admission, fault.

The examples/basic/main.go needs a reachable cluster; without `kubectl`/a cluster `check.sh`
skips explicitly. Unit tests run against a fake clientset.
