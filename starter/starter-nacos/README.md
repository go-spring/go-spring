# starter-nacos

[English](README.md) | [中文](README_CN.md)

`starter-nacos` is the **shared Nacos adapter** for the Nacos-backed starters —
`starter-config-nacos`, `starter-discovery-nacos` and `starter-governance-nacos`.
It is a *component* starter, not a leaf one:

- it declares **no `init()`** and registers **no bean** — importing it is inert;
- it owns the ONE definition of the server connection block ([`Settings`](config.go))
  and of how the SDK's config and naming clients are built from it
  ([`ClientParam`](client.go), plus [`NewConfigClient`](client.go) /
  [`NewNamingClient`](client.go) returning our own concrete
  [`ConfigClient`](client.go) / [`NamingClient`](client.go) wrappers, whose
  method sets carry the used SDK surface and the startup probes);
- each capability starter embeds `Settings` anonymously in its own config block
  (the keys bind flat: `server`, `namespace`, `username`, `password`,
  `timeout-ms`, `tls.*`), calls the constructor from its own constructor, and
  keeps owning — and closing — its client.

## Usage (from a capability starter)

```go
import nacosstarter "go-spring.org/starter-nacos"

type Config struct {
	nacosstarter.Settings                 // server / namespace / username / password / timeout-ms / tls.*
	Group string `value:"${group:=DEFAULT_GROUP}"`  // capability policy stays here
}

cli, err := nacosstarter.NewNamingClient(c.Settings)
if err != nil { return err }
defer cli.Close()                        // the caller owns the client

if c.Ping {
	if err := cli.Probe(ctx, c.Namespace, c.Group); err != nil {
		return err
	}
}
```

A capability whose timeout key predates the shared one (governance's
`dial-timeout`) keeps its own key and copies it into `Settings.TimeoutMs`
before constructing.

Applications do not import this module directly; they import the capability
starter they need.
