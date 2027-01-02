# starter-nacos

[English](README.md) | [中文](README_CN.md)

`starter-nacos` is the **shared Nacos adapter** used only by the Nacos-backed
capability starters — `starter-config-nacos`, `starter-discovery-nacos` and
`starter-governance-nacos`. **Applications do not depend on it directly**; they
depend on the capability starter they need.

It is a *component* starter, not a leaf one:

- it declares **no `init()`** and registers **no bean** — importing it is inert;
- it owns the ONE definition of the server connection block ([`Settings`](config.go))
  and of how the SDK's config and naming clients are built from it
  ([`ClientParam`](client.go), plus [`NewConfigClient`](client.go) /
  [`NewNamingClient`](client.go) returning our own concrete
  [`ConfigClient`](client.go) / [`NamingClient`](client.go) wrappers, whose
  method sets carry the used SDK surface and the startup probes);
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
| `server` | (required) | Nacos address: one `host:port`, or a comma-separated cluster list (Go-Spring's list binding for `[]string`, each entry trimmed). |
| `namespace` | (empty, public) | Namespace id. |
| `username` / `password` | (empty) | Auth credentials; empty for anonymous servers. |
| `timeout` | `5s` | Per-call timeout, including the startup probe (when `ping=true`). The SDK speaks milliseconds; the key stays a duration like every other timeout. |
| `scheme` | (empty, SDK default `http`) | Server scheme; set for HTTPS or a uniform scheme. |
| `context-path` | (empty, SDK default `/nacos`) | Server context path; set behind a gateway/reverse proxy. |
| `grpc-port` | `0` (SDK default: server port + 1000) | Server gRPC port; set when the port map differs. |
| `log-dir` | (empty, SDK default `./log` under the working directory) | SDK log directory; the container working directory may be read-only. |
| `cache-dir` | (empty, SDK default `./cache` under the working directory) | SDK snapshot cache directory. The SDK's snapshot fallback on a failed config read is disabled, so an unreachable server is an error, never stale local content. |
| `log-level` | (empty, `info`) | `debug` / `info` / `warn` / `error`; an invalid value fails client construction. |
| `tls.*` | off | Shared TLS block (`enabled` / `ca-file` / `cert-file` / `key-file` / `insecure-skip-verify` / `server-name`). |

A missing or empty `server` fails at **binding time** (`expr:"len($) > 0"`,
fail-loud — never a silent localhost).

## Boundary: no governance, no instrumentation

This adapter answers only "which Nacos, and how to connect". It carries no
governance (retry / rate-limit / breaker / fault injection) and no
instrumentation:

- These calls target the config/registry center itself, not a business service,
  so they have no Service identity for the governance chain to attach to;
- The semantics are only visible in the capability layer (register, deregister,
  resolve, startup probe), so observability is emitted there as semantic events
  (e.g. `starter-discovery-nacos`'s `discovery.Observer` /
  `registration.Observer`) — not as generic RPC metrics in this layer;
- Connection behavior (`timeout`, `tls.*`, ...) is **startup-time static
  config**; only the synchronized content (config values, rule documents,
  instance lists) changes at runtime.

The ctx-explicit method set is the seam a future interceptor would use; until
then this layer stays stateless, uninstrumented and policy-free.

## Usage (from a capability starter)

```go
import (
	"context"

	"go-spring.org/starter-nacos"
)

type nacosConfig struct {
	StarterNacos.Settings                          // connection keys, flat — see the table above
	Group string `value:"${group:=DEFAULT_GROUP}"` // capability policy stays local
	Ping  bool   `value:"${ping:=false}"`
}

cli, err := StarterNacos.NewNamingClient(c.Settings)
if err != nil {
	return err
}
defer cli.Close() // the capability starter owns and closes the client

if c.Ping {
	if err := cli.Probe(context.Background(), c.Namespace, c.Group); err != nil {
		return err
	}
}
```


## For maintainers: adding a Nacos-backed capability

1. Embed `Settings` anonymously in the capability config; keep dataIds, groups,
   clusters and `ping` / `health` switches in the capability's own struct.
2. Call `NewConfigClient` / `NewNamingClient` from the constructor; the
   capability starter owns the client and closes it on bean Destroy.
3. When `ping` is on, use `Probe(ctx, namespace, group)` as the startup check —
   it is a direct call, outside any governance chain.
4. A new **connection-level** knob (address, timeout, TLS, SDK file locations,
   ...) goes into `Settings` + `ClientParam`, so every Nacos capability inherits
   it; never a capability semantic.
5. **Semantic** observability (register, resolve, ...) is emitted in the
   capability layer (see `starter-discovery-nacos`'s observers); this layer
   emits nothing and grows no interceptor.

## Runnable examples

Each capability starter ships an example that smoke-tests against a real Nacos:

- [starter-config-nacos/examples/basic/go.sum](../starter-config-nacos/examples/basic/go.sum)
- [starter-discovery-nacos/examples/basic/README.md](../starter-discovery-nacos/examples/basic/README.md)
- [starter-governance-nacos/examples/basic/main.go](../starter-governance-nacos/examples/basic/main.go)
