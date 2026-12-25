# starter-etcd

[English](README.md) | [中文](README_CN.md)

`starter-etcd` is the **shared etcd adapter** used only by the etcd-backed
capability starters — `starter-config-etcd`, `starter-discovery-etcd`,
`starter-governance-etcd` and `starter-lock-etcd`. **Applications do not depend
on it directly**; they depend on the capability starter they need.

It is a *component* starter, not a leaf one:

- it declares **no `init()`** and registers **no bean** — importing it is inert;
- it owns the ONE definition of the connection block ([`Settings`](config.go))
  and of how a `clientv3.Client` is built from it ([`ClientParam`](client.go)
  translates the block into the SDK's `clientv3.Config`; [`New`](client.go)
  returns our own concrete [`Client`](client.go) wrapper, whose method set
  carries the used SDK surface and the startup probe);
- each capability starter embeds `Settings` anonymously in its own config block
  (the keys bind flat — see [Connection settings](#connection-settings)), calls
  the constructor from its own constructor, and keeps owning — and closing — its
  client.

## Connection settings

A capability starter embeds `Settings` anonymously, so these keys bind **flat**
under its own prefix (e.g. `spring.discovery.main.<key>`). Defaults exist
only where omitting the key is a valid configuration.

| Key | Default | Description |
|---|---|---|
| `endpoints` | (required) | etcd node addresses: one `host:port`, or a comma-separated cluster list (Go-Spring's list binding for `[]string`, each entry trimmed). |
| `username` / `password` | (empty) | Auth credentials; empty for anonymous clusters. |
| `dial-timeout` | `5s` | Connection-establishment timeout. The key keeps the SDK's native `DialTimeout` name; it is not a probe budget. |
| `ping` | `false` | Startup connectivity probe: one `Status` against the first endpoint, run by the capability constructor. Off by default so a cluster that is not up yet does not block boot. |
| `ping-timeout` | `1500ms` | Budget of the `ping` startup probe. |
| `health` | `true` | Whether the capability contributes a `health.Indicator` for this block (readiness/startup via starter-actuator). |
| `tls.*` | off | Shared TLS block (`enabled` / `ca-file` / `cert-file` / `key-file` / `insecure-skip-verify` / `server-name`). |

A missing or empty `endpoints` fails at **binding time** (`expr:"len($) > 0"`,
fail-loud — never a silent localhost).

## Boundary: no governance, no instrumentation

This adapter answers only "which etcd, and how to connect". It carries no
governance (retry / rate-limit / breaker / fault injection) and no
instrumentation:

- These calls target the config/registry center itself, not a business service,
  so they have no Service identity for the governance chain to attach to;
- The semantics are only visible in the capability layer (register, deregister,
  resolve, startup probe), so observability is emitted there as semantic events
  — not as generic RPC metrics in this layer;
- Connection behavior (`dial-timeout`, `tls.*`, ...) is **startup-time static
  config**; only the synchronized content (config values, rule documents,
  instance lists) changes at runtime.

The method set already takes ctx on every call — the seam a future interceptor
would use; until then this layer stays stateless, uninstrumented and
policy-free.

## Usage (from a capability starter)

```go
import (
	"context"

	"go-spring.org/starter-etcd"
)

type etcdConfig struct {
	StarterEtcd.Settings                     // connection keys + ping/health, flat — see the table above
	TTL time.Duration `value:"${ttl:=30s}"`  // capability policy stays local
}

cli, err := StarterEtcd.New(c.Settings)
if err != nil {
	return err
}
defer cli.Close() // the capability starter owns and closes the client

if c.Ping {
	ctx, cancel := context.WithTimeout(context.Background(), c.PingTimeout)
	defer cancel()
	if err := cli.Probe(ctx, c.Endpoints[0]); err != nil {
		return err
	}
}
```

## For maintainers: adding an etcd-backed capability

1. Embed `Settings` anonymously in the capability config; keep lease TTLs and
   key prefixes in the capability's own struct. The `ping` / `health` switches
   are shared and live in `Settings`.
2. Call `New` from the constructor; the capability starter owns the client and
   closes it on bean Destroy.
3. When `ping` is on, use `Probe(ctx, endpoint)` as the startup check — one
   `Status` call against a node, which also proves the credentials and TLS
   material; it is a direct call, outside any governance chain. `Probe` sets no
   timeout of its own: the budget travels in the caller's ctx, taken from the
   shared `ping-timeout` key — the convention every ping-enabled starter
   follows.
4. A new **connection-level** knob (address, timeout, TLS, ...) goes into
   `Settings` + `ClientParam`, so every etcd capability inherits it; never a
   capability semantic. The same holds for a knob that is identical for every
   capability, like the `ping` / `health` switches.
5. **Semantic** observability (register, resolve, ...) is emitted in the
   capability layer; this layer emits nothing and grows no interceptor.

## Runnable examples

Each capability starter ships an example that smoke-tests against a real etcd:

- [starter-config-etcd/examples/basic/conf/app.properties](../starter-config-etcd/examples/basic/conf/app.properties)
- [starter-discovery-etcd/examples/basic/docker-compose.yml](../starter-discovery-etcd/examples/basic/docker-compose.yml)
- [starter-governance-etcd/examples/basic/main.go](../starter-governance-etcd/examples/basic/main.go)
- [starter-lock-etcd/examples/basic/observability.go](../starter-lock-etcd/examples/basic/observability.go)
