# starter-etcd

[English](README.md) | [中文](README_CN.md)

`starter-etcd` is the **shared etcd adapter** for the etcd-backed starters —
`starter-config-etcd`, `starter-discovery-etcd`, `starter-governance-etcd` and
`starter-lock-etcd`. It is a *component* starter, not a leaf one:

- it declares **no `init()`** and registers **no bean** — importing it is inert;
- it owns the ONE definition of the etcd connection block ([`Settings`](config.go))
  and of how a `clientv3.Client` is built from it ([`New`](client.go) returns our
  own [`Client`](client.go) wrapper, whose method set carries the used SDK
  surface plus [`Client.Probe`](client.go));
- each capability starter embeds `Settings` anonymously in its own config block
  (the keys bind flat: `endpoints`, `username`, `password`, `dial-timeout`,
  `tls.*`), calls `New` from its own constructor, and keeps owning — and
  closing — its client.

## Usage (from a capability starter)

```go
import etcdstarter "go-spring.org/starter-etcd"

type Config struct {
	etcdstarter.Settings              // endpoints / username / password / dial-timeout / tls.*
	TTL  time.Duration `value:"${ttl:=30s}"`   // capability policy stays here
}

cli, err := etcdstarter.New(c.Settings)   // *Client: our wrapper over the SDK
if err != nil { return err }
defer cli.Close()                        // the caller owns the client

if c.Ping {
	if err := cli.Probe(ctx, c.Endpoints[0], c.DialTimeout); err != nil {
		return err
	}
}
```

Applications do not import this module directly; they import the capability
starter they need.
