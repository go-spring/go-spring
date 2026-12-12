# starter-dubbo

[English](README.md) | [中文](README_CN.md)

`starter-dubbo` follows dubbo-go's own model: one process-level `dubbo.Instance`
plus one server per configured entry. It has **one configuration path**, not a
set of parallel hooks:

- native capabilities → a dubbo-go `dubbogo.yaml`
- endpoints → `spring.dubbo.server.<name>`
- service registration → one `RegisterFunc` bean

```go
func init() {
	gs.Provide(func(repo *Repo) StarterDubbo.RegisterFunc {
		return func(name string, s *server.Server) error {
			return greet.RegisterGreetServiceHandler(s, &GreetServiceImpl{repo: repo})
		}
	})
}
```

```properties
spring.dubbo.global.config-file=conf/dubbogo.yaml

spring.dubbo.server.api.addr=127.0.0.1:20000
```

```yaml
# conf/dubbogo.yaml
dubbo:
  application:
    name: greeter
  registries:
    zk:
      protocol: zookeeper
      address: 127.0.0.1:2181
```

## Configuration

### `spring.dubbo.global` — the process-level instance

| Key | Default | Description |
| --- | --- | --- |
| `spring.dubbo.global.name` | `go-spring` | dubbo application name; the identity dubbo-go registers and stamps on its internal services |
| `spring.dubbo.global.config-file` | — | path to a native `dubbogo.yaml`; see below |

### `spring.dubbo.server.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.dubbo.server.<name>.addr` | — (required) | listen address `host:port`; the server does not exist without it |
| `spring.dubbo.server.<name>.protocol` | `tri` | dubbo protocol: `tri`, `dubbo`, `jsonrpc` or `rest` |
| `spring.dubbo.server.<name>.register-func` | — | name of the `RegisterFunc` bean that registers this server's services. Empty means the single `RegisterFunc` bean in the container — fine while it is the only one, an error once several are registered (then name the one to use) |

The bean is `dubbo.<name>`; `<name>` is also the protocol config ID accepted by
dubbo-go.

## Native `dubbogo.yaml`

The file's `dubbo:` block is unmarshaled straight into dubbo-go's
`InstanceOptions` — no field-by-field translation and no Go-Spring mirror — so
registries, config center, metadata report, metrics, otel tracing, TLS,
graceful shutdown, logger, router, provider/consumer defaults and protocol
tuning are configured exactly as dubbo-go documents them.

Protocols in the file tune servers by kind: a server whose entry names
`protocol=tri` uses the file's `protocols` entry for `tri`; the entry still
supplies the endpoint and the protocol id.

```yaml
dubbo:
  application:
    name: greeter
  protocols:
    tri:
      name: tri
      triple:
        max-server-recv-msg-size: 4KiB
```

Rules worth knowing:

- Read once at construction; a missing or malformed file stops startup with an
  error. dubbo-go's active-profile, `${...}` placeholder and hot-reload
  behaviors are runtime loader features and are not applied.
- The file is layered over `spring.dubbo.global.name`: a name in the file wins.
- Two `protocols` entries naming the same kind cannot both apply, so
  construction fails instead of picking one at random.

## Registering services

`RegisterFunc func(name string, s *server.Server) error` is the only code seam.
It is the switch that creates the server beans (without one there is nothing to
serve and no `gs.Server` is registered) and receives the native `*server.Server`,
so every service-level option — group/version, cluster, load balance, retries,
serialization, accesslog, tps/execute limit, token, auth, filters — is passed at
registration time.

Which bean an entry uses is explicit config, never a bean-naming convention:
`register-func` names it, and an empty key means the single `RegisterFunc` bean.
Two usages, pick one per process:

**One dispatcher.** A single `RegisterFunc` bean; every entry omits
`register-func` and the function switches on `name`. Modularity stays in
ordinary Go: each package exports its own register function and the switch calls
it.

**One bean per server.** N named `RegisterFunc` beans; each entry sets
`register-func` to the bean it uses. Best when server modules own their wiring
and no central switch should exist.

The two cannot be mixed through the empty key: once more than one `RegisterFunc`
bean exists, an entry that omits `register-func` is an ambiguity error. That is
deliberate — the selection is always visible in configuration.

## Capability coverage

| Dubbo capability | How to use it under Go-Spring |
| --- | --- |
| application, registries, config center, metadata report, metrics, otel tracing, TLS, shutdown, logger, router, provider/consumer defaults, custom, profiles | native `dubbogo.yaml` |
| protocol tuning (triple keep-alive, message-size limits, protocol params) | `protocols:` in the file, matched by the entry's protocol kind |
| endpoints and protocol id | `spring.dubbo.server.<name>.addr/protocol` |
| service registration and service-level config (group, version, cluster, load balance, retries, serialization, accesslog, tps/execute limit, token, auth, filter) | `RegisterFunc` → `s.Register(..., server.With...)` |
| choosing registration beans | `spring.dubbo.server.<name>.register-func` |
| consumers / clients | inject the process-level `*dubbo.Instance` and call `NewClient`; the file's registries and `consumer:` defaults apply |
| several servers in one process | one `spring.dubbo.server.<name>` entry per server; different protocol kinds |

There is deliberately no code-level instance/server options hook: if a
capability has a native config form, the file is the path.

## Examples

| Directory | What it shows |
| --- | --- |
| [`example-basic`](example-basic/) | one server without a registry: the centralized shape (a single `RegisterFunc` that dispatches on `name`) with an injected bean, application/module from the native file; business error, consumer timeout and Triple metadata |
| [`example-classic-dubbo`](example-classic-dubbo/) | the classic Dubbo/Hessian2 protocol and the Java-interop path: a Java-style dotted interface name, etcd discovery, a Go consumer |
| [`example-discovery-etcd`](example-discovery-etcd/) | Triple + etcd discovery: provider and consumer are separate processes |
| [`example-discovery-nacos`](example-discovery-nacos/) | Triple + Nacos discovery: provider and consumer are separate processes; the consumer resolves by interface and group |
| [`example-discovery-polaris`](example-discovery-polaris/) | Triple + Polaris discovery: provider and consumer are separate processes |
| [`example-jsonrpc`](example-jsonrpc/) | the JSON-RPC protocol: plain structs marshalled as JSON, callable by any HTTP/JSON client; etcd discovery and a Go consumer |
| [`example-observability-stack`](example-observability-stack/) | the full observability backend: Triple + etcd with Prometheus, Jaeger and Loki/Promtail in docker; the one example that keeps the real stack |
| [`example-rest`](example-rest/) | the REST protocol: a `RestServiceConfig` map pins methods to HTTP routes on both sides; etcd discovery and a consumer that never names the address |
| [`example-multi-server-per-server`](example-multi-server-per-server/) | ONE instance serving TWO servers on different protocols, each selecting its own named `RegisterFunc` via `register-func`, with the tri protocol tuned in the native file; shows why different protocol kinds can coexist |
| [`example-multi-server-dispatch`](example-multi-server-dispatch/) | the centralized shape: ONE instance, TWO servers on different protocols, and a single `RegisterFunc` dispatching on the entry name; same two services as above, no `register-func` keys |
| [`example-stream`](example-stream/) | Triple streaming in all three modes: server streaming `Count`, client streaming `Sum` and bidirectional `Talk`; the generated `MethodInfo` table dispatches each stream |
| [`example-tls`](example-tls/) | Triple over mutual TLS configured in a native `dubbogo.yaml` (`tls_config`); certificates are generated at startup, and a client without a certificate is rejected |
| [`example-retry`](example-retry/) | the default failover cluster and `client.WithClientRetries`: the same handler succeeds on the third attempt with retries=2 and fails on the first with retries=0 |
| [`example-discovery-zookeeper`](example-discovery-zookeeper/) | service discovery through ZooKeeper configured in a native `conf/dubbogo.yaml`; the consumer is built on the same injected instance (`consumer:` defaults apply) and resolves the interface and group with no address configured |
| [`example-observability`](example-observability/) | RPC metrics and spans configured in a native `dubbogo.yaml` (`metrics` + `otel.tracing`); `check.sh` asserts the Prometheus counters and the flushed stdout span |

## Lifecycle

A bad address or an unparsable config file fails at construction. `Run` serves
after the readiness signal. dubbo-go's `*server.Server` has no `Stop`: `Serve`
blocks on an unbounded select and dubbo-go's graceful shutdown is driven by its
own OS signal handler (installed by `NewServer`). `Stop` therefore only makes
`Run` return and lets Go-Spring finish; the listener is released when the
process exits.

## Limits worth knowing

- **At most one served server per protocol kind.** dubbo-go exports its internal
  health and reflection services into process-global maps keyed by the protocol
  kind, so a second served server on the same kind fails at startup with
  `service already defined`. Servers on different kinds (`tri` + `dubbo`) serve
  side by side; verify against your dubbo-go version before relying on more.
- **Provider/consumer config applies to the whole instance.** Per-server
  differentiation is the protocol kind and the registered services; there is no
  per-server native option hook.
- **Graceful shutdown is dubbo-go's.** `NewServer` installs dubbo-go's signal
  handler, which calls `os.Exit` after its own drain steps; configure it through
  the file's `shutdown:` block.
- **Per-call timeout is overwritten.** `client.WithCallRequestTimeout` sets an
  invocation attachment, which Triple's `parseAttachments` replaces with the URL
  timeout; configure the timeout at the consumer level
  (`client.WithClientRequestTimeout`) instead.
- **Two names.** `spring.dubbo.global.name` (or `application.name` in the native
  file) is the dubbo application name; the `${name}` in
  `spring.dubbo.server.<name>` is the Go-Spring server name (bean
  `dubbo.<name>` and the protocol config ID).
