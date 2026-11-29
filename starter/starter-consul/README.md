# starter-consul

[English](README.md) | [中文](README_CN.md)

`starter-consul` is the **shared Consul adapter** for the Consul-backed
starters — `starter-config-consul`, `starter-discovery-consul` and
`starter-lock-consul`. It is a *component* starter, not a leaf one:

- it declares **no `init()`** and registers **no bean** — importing it is inert;
- it owns the ONE definition of the agent connection block ([`Settings`](config.go))
  and of how a Consul `api.Client` is built from it ([`Config`](client.go),
  [`New`](client.go) returning our own [`Client`](client.go) type — a wrapper that
  carries the used SDK surface plus the startup probe, with `context.Context`
  explicit so a future interceptor can wrap it). Callers hold the concrete
  `*Client`; tests stub its methods with gs-mock's struct-method mocking or a
  real fake agent.
- each capability starter embeds `Settings` anonymously in its own config block
  (the keys bind flat: `address`, `scheme`, `token`, `datacenter`, `namespace`,
  `tls.*`), calls `New` from its own constructor, and keeps owning its client.

The scheme rule is shared too: `tls.enabled=true` implies `https` unless a
non-http scheme is named, so a TLS-enabled agent does not silently talk
plaintext.

## Usage (from a capability starter)

```go
import consulstarter "go-spring.org/starter-consul"

type Config struct {
	consulstarter.Settings                       // address / scheme / token / datacenter / namespace / tls.*
	TTL time.Duration `value:"${ttl:=30s}"`      // capability policy stays here
}

cli, err := consulstarter.New(c.Settings)
if err != nil { return err }

if c.Ping {
	if err := cli.Probe(ctx); err != nil {
		return err
	}
}
```

Applications do not import this module directly; they import the capability
starter they need.
