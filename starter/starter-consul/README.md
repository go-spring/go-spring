# starter-consul

[English](README.md) | [中文](README_CN.md)

`starter-consul` is the **shared Consul adapter** used only by the
Consul-backed capability starters — `starter-config-consul`,
`starter-discovery-consul` and `starter-lock-consul`. **Applications do not
depend on it directly**; they depend on the capability starter they need.

It is a *component* starter, not a leaf one:

- it declares **no `init()`** and registers **no bean** — importing it is inert;
- it owns the ONE definition of the agent connection block
  ([`Settings`](config.go)) and of how a Consul `api.Client` is built from it
  ([`ClientParam`](client.go) translates the block into the SDK's `api.Config`;
  [`New`](client.go) returns our own concrete [`Client`](client.go) wrapper,
  whose method set carries the used SDK surface and the startup probe, with
  `context.Context` explicit so a future interceptor can wrap it);
- each capability starter embeds `Settings` anonymously in its own config block
  (the keys bind flat — see [Connection settings](#connection-settings)), calls
  the constructor from its own constructor, and keeps owning its client.

The scheme rule is shared too: `tls.enabled=true` implies `https` unless a
non-http scheme is named, so a TLS-enabled agent does not silently talk
plaintext.

## Connection settings

A capability starter embeds `Settings` anonymously, so these keys bind **flat**
under its own prefix (e.g. `spring.discovery.main.<key>`). Defaults
exist only where omitting the key is a valid configuration.

| Key | Default | Description |
|---|---|---|
| `address` | (required) | Agent address: a `host:port` such as `127.0.0.1:8500`, or a full `scheme://host:port[/prefix]` — the SDK splits the scheme out and a path becomes a reverse-proxy prefix. |
| `scheme` | `http` | `http` / `https`; `tls.enabled=true` with an `http` scheme implies `https`. An invalid value fails at **binding time** (`expr:"$ in ['http', 'https']"`). |
| `token` | (empty) | ACL token; empty for no ACL. |
| `datacenter` | (empty, the agent's dc) | Datacenter requests target. |
| `namespace` | (empty) | Consul Enterprise namespace. |
| `tls.*` | off | Shared TLS block (`enabled` / `ca-file` / `cert-file` / `key-file` / `insecure-skip-verify` / `server-name`); `server-name` overrides the hostname checked against the certificate when dialing by IP. |

The probe and health switches (`ping` / `ping-timeout` / `health`) are not in
`Settings`: they are capability policy, declared by each capability starter in
its own `Config` beside the TTL and key prefix; the bound keys are unchanged
(`spring.<capability>.<instance>.ping`, ...).

A missing or empty `address` fails at **binding time** (`expr:"$ != ''"`,
fail-loud — never the SDK's own silent `127.0.0.1:8500` default).

The Consul SDK has no connection lifecycle — `api.Client` is a stateless HTTP
client — so this layer has no `Close`; the capability starter just holds it,
with nothing to release on Destroy.

## Boundary: no governance, no instrumentation

This adapter answers only "which agent, and how to connect". It carries no
governance (retry / rate-limit / breaker / fault injection) and no
instrumentation:

- These calls target the config/registry center itself, not a business service,
  so they have no Service identity for the governance chain to attach to;
- The semantics are only visible in the capability layer (register, deregister,
  resolve, startup probe), so observability is emitted there as semantic events
  — not as generic RPC metrics in this layer;
- Connection behavior (`scheme`, `tls.*`, ...) is **startup-time static
  config**; only the synchronized content (config values, instance lists)
  changes at runtime.

The SDK takes ctx through `QueryOptions`; this layer lifts it to an explicit
parameter — the seam a future interceptor would use. Until then this layer
stays stateless, uninstrumented and policy-free.

## Usage (from a capability starter)

```go
import (
	"context"

	"go-spring.org/starter-consul"
)

type consulConfig struct {
	StarterConsul.Settings                          // connection keys, flat — see the table above
	TTL  time.Duration `value:"${ttl:=30s}"`        // capability policy stays local
	Ping        bool          `value:"${ping:=false}"`
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`
	Health      bool          `value:"${health:=true}"`
}

cli, err := StarterConsul.New(c.Settings)
if err != nil {
	return err
}

if c.Ping {
	pctx, cancel := context.WithTimeout(context.Background(), c.PingTimeout)
	defer cancel()
	if err := cli.Probe(pctx); err != nil {
		return err
	}
}
```

## For maintainers: adding a Consul-backed capability

1. Embed `Settings` anonymously in the capability config; keep session TTLs,
   health-check intervals, key prefixes and the `ping` / `ping-timeout` /
   `health` probe switches in the capability's own struct.
2. Call `New` from the constructor; the capability starter owns the client (the
   SDK has no connection lifecycle, so there is nothing to close).
3. When `ping` is on, use `Probe(ctx)` as the startup check — one catalog
   listing, which also proves the token and TLS material; it is a direct call,
   outside any governance chain. `Probe` sets no timeout of its own: the
   budget travels in the caller's ctx, taken from the capability's own
   `ping-timeout` key — the convention every ping-enabled starter follows.
4. A new **connection-level** knob (address, timeout, TLS, ...) goes into
   `Settings` + `ClientParam`, so every Consul capability inherits it; never a
   capability semantic.
5. **Semantic** observability (register, resolve, ...) is emitted in the
   capability layer; this layer emits nothing and grows no interceptor.

## Runnable examples

Each capability starter ships an example that smoke-tests against a real Consul:

- [starter-config-consul/examples/basic/](../starter-config-consul/examples/basic/)
- [starter-discovery-consul/examples/basic/conf/app.properties](../starter-discovery-consul/examples/basic/conf/app.properties)
- [starter-lock-consul/examples/basic/conf/app.properties](../starter-lock-consul/examples/basic/conf/app.properties)
