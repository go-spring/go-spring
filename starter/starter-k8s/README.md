# starter-k8s

[English](README.md) | [中文](README_CN.md)

`starter-k8s` is the **shared Kubernetes adapter** for the k8s-backed starters —
`starter-config-k8s`, `starter-discovery-k8s` and `starter-lock-k8s`. It is a
*component* starter, not a leaf one:

- it declares **no `init()`** and registers **no bean** — importing it is inert;
- it owns the ONE place the REST config is chosen (in-cluster when no
  kubeconfig is given, otherwise from the file) and the clientset is built:
  [`Settings`](config.go), [`RESTConfig`](client.go), [`NewClientset`](client.go);
- each capability starter embeds `Settings` anonymously in its own config block
  (the `kubeconfig` key binds flat), calls `NewClientset` from its own
  constructor, and keeps owning its client.

Namespaces, object kinds, lease names and RBAC expectations stay in the
capability that means them.

## Usage (from a capability starter)

```go
import k8sstarter "go-spring.org/starter-k8s"

type Config struct {
	k8sstarter.Settings                            // kubeconfig (empty = in-cluster)
	Namespace string `value:"${namespace:=default}"` // capability policy stays here
}

cli, err := k8sstarter.NewClientset(c.Settings)
if err != nil { return err }                      // bad config fails at startup
```

Applications do not import this module directly; they import the capability
starter they need.
