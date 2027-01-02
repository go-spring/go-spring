# starter-dubbo

[English](README.md) | [中文](README_CN.md)

Runs dubbo-go inside a Go-Spring application: one process-level
`dubbo.Instance` and one server per configured entry. Everything dubbo-go itself
understands — registries, config center, provider/consumer defaults, protocol
tuning — comes from one native `dubbogo.yaml`; Go-Spring only decides which
servers exist and where they listen, and the application's `Server` bean
registers each server's services. Design notes live in the package docs
(`go doc go-spring.org/starter-dubbo`).

## Quick start

```go
type apiServer struct {
	asm  *StarterDubbo.Assembly // the standard assembly lives on this bean
	repo *Repo
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, runtime *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	return instance, greet.RegisterGreetServiceHandler(instance.Native, &GreetServiceImpl{repo: s.repo})
}

func init() {
	gs.Provide(func(asm *StarterDubbo.Assembly, repo *Repo) StarterDubbo.Server { return &apiServer{asm, repo} }).Name("api")
}
```

```properties
spring.dubbo.global.config-file=conf/dubbogo.yaml

spring.dubbo.server.api.addr=127.0.0.1:20000
spring.dubbo.server.api.protocol=tri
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
| `spring.dubbo.global.config-file` | — (required) | path to a native `dubbogo.yaml`. The file owns the application identity (`application.name` is required) and TLS (`tls_config`), so there is no `spring.dubbo.*.tls` key |

### `spring.dubbo.server.<name>` — one server

| Key | Default | Description |
| --- | --- | --- |
| `spring.dubbo.server.<name>.addr` | — (required) | listen address `host:port` |
| `spring.dubbo.server.<name>.protocol` | — (required) | dubbo protocol: `tri`, `dubbo`, `jsonrpc` or `rest` |

The server bean is named `<name>`; the map key of the protocol config is the
protocol kind the entry names (`protocol`), matching the `protocol-ids` value
dubbogo.yaml writes.

## Native `dubbogo.yaml`

The file's `dubbo:` block is unmarshaled straight into dubbo-go's
`InstanceOptions` — no field-by-field translation and no Go-Spring mirror.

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

- Read once at construction; a missing or malformed file stops startup.
  dubbo-go's active-profile, `${...}` placeholder and hot-reload behaviors are
  not applied.
- `application.name` is required; the starter has no property mirror for the
  application identity.
- An entry keyed by the kind wins over one that merely names it. Two entries
  that only *name* the same kind fail at construction instead of picking one at
  random.
- `provider.services:` supplies per-service defaults, matched by the handler's
  reference name or by its `interface` field; options passed through
  `server.With...` take precedence. It does not bind an implementation to an
  interface — that binding stays in code.

## Building the server

`Server` is the only code seam:

```go
type Server interface {
	Build(ctx context.Context, name string, config ServerConfig, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once per entry with the entry's name and `ServerConfig`, and
returns the server ready to serve; the starter wraps it as the entry's
`ServerStarter`, which owns the lifecycle. Every entry `spring.dubbo.server.<name>`
requires exactly one `Server` bean, named `<name>`; an entry without one fails
construction. There is no selection key. The starter registers the `*Assembly`
bean, and [Assembly.NewServer] on it is the standard assembly — the shared
instance, this entry's protocol and the file's provider defaults, no service
registered. Because `Server` is a bean, it injects the `*Assembly` and whatever
the services need. Services are registered on `Instance.Native`, so every
service-level option — group/version, cluster, load balance, retries,
serialization, accesslog, tps/execute limit, token, auth, filters — is passed at
registration time.

Two customization shapes:

- **ADD to the default.** Inject the `*Assembly` bean and call
  `asm.NewServer(name, c)`, then register services on `instance.Native`. This is
  the quick-start shape.
- **REPLACE the server options.** The same call with native `server.Option`s
  — `asm.NewServer(name, c, opts...)` — then register the services on the
  result.

A server with different services is another `Server` bean
(`examples/multi-server-different-routes`), never a branch on the name a Server
bean is handed — `scripts/check-driver-name.sh` rejects it.

## Clients

The starter provides one process-level `*client.Client`, built from the same
file, so `consumer:`, registries and TLS apply to every reference. Turn it into
typed stubs yourself; one bean per reference dials once:

```go
gs.Provide(greet.NewGreetService)   // *client.Client is autowired
```

A reference that needs its own options wraps the constructor:

```go
gs.Provide(func(cli *client.Client) (greet.GreetService, error) {
	return greet.NewGreetService(cli, client.WithProtocol("dubbo"), client.WithRetries(0))
})
```

Reference options are code, not configuration.

## Capability coverage

| Dubbo capability | How to use it under Go-Spring |
| --- | --- |
| application, registries, config center, metadata report, metrics, otel tracing, TLS (`tls_config`), shutdown, logger, router, provider/consumer defaults, custom, profiles | native `dubbogo.yaml` |
| protocol tuning (triple keep-alive, message-size limits, protocol params) | `protocols:` in the file, matched by the entry's protocol kind |
| endpoints and protocol id | `spring.dubbo.server.<name>.addr/protocol` |
| service registration and service-level config (group, version, cluster, load balance, retries, serialization, accesslog, tps/execute limit, token, auth, filter) | `Server` bean → `instance.Native.Register(..., server.With...)` |
| per-server native server options | `asm.NewServer(name, c, opts...)` in the `Server` bean |
| consumers / clients | inject the starter's `*client.Client`, then `gs.Provide(greet.NewGreetService)` — one typed reference bean per service, dialed once |
| reference options (protocol, group, version, retries) | `client.With...` in the application's wrapper constructor; code, not configuration |
| several servers in one process | one `spring.dubbo.server.<name>` entry per server; different protocol kinds |

## Config center

`config-center:` is dubbo-go's: the center is read during `dubbo.NewInstance`
and wins over the local file for every field it carries.

- `spring.dubbo.*` decides which servers exist and where they listen.
- The file, and through it the center, decides the instance and RPC-level
  provider/consumer defaults.
- Do not configure the same setting in both: a center override of
  `spring.dubbo.*` is not possible.

Servers read the live `InstanceOptions`, so center-applied provider and protocol
overrides reach them. See [`examples/config-center`](examples/config-center/).

## Plugins

dubbo-go's extension model is **code registers the capability, config selects it
by name**: call `common/extension.SetXxx(name, factory)` and name that `name` in
`dubbogo.yaml` (`provider.filter`, `cluster`, `loadbalance`, a protocol or
registry id, ...). The built-in implementations are already installed by the
`imports` package the starter imports.

What differs by plugin kind is *when* the name is resolved, which decides
whether the factory can capture Go-Spring beans:

| Plugin kind | Resolved when | Register from |
| --- | --- | --- |
| provider filter, cluster, load balance, router | per call / during Export (inside `Serve`) | the `Server` bean or any bean constructor; can capture injected beans |
| consumer filter | during `Dial`/Refer, when the reference filter chain is built | a bean the typed reference depends on; can capture injected beans |
| registry, config center, metadata report, otel exporter, logger | while `dubbo.NewInstance` builds the instance | package `init()`; no injected dependencies |

`provider.filter` and `consumer.filter` **replace** the respective default filter
lists rather than appending to them; list the built-ins you still need in the
same value. See [`examples/provider-filter`](examples/provider-filter/) and
[`examples/client-filter`](examples/client-filter/).

## Logging

The starter logs lifecycle events only — starting, failed and shutting down at
info. All RPC-side logging is dubbo-go's, configured by the
file's `logger:` block and independent of Go-Spring's log settings; metrics and
tracing work the same way (`metrics:`, `otel:`). To correlate, read the trace
context from the handler's `ctx` in application code.

```yaml
dubbo:
  logger:
    level: warn
    format: json
    appender: console
```

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic`](examples/basic/) | one server without a registry: a `Server` bean with an injected dependency, application/module from the native file; business error, consumer timeout and Triple metadata |
| [`examples/classic-dubbo`](examples/classic-dubbo/) | the classic Dubbo/Hessian2 protocol and the Java-interop path: a Java-style dotted interface name, etcd discovery, a Go consumer |
| [`examples/client-filter`](examples/client-filter/) | a custom consumer filter registered by `extension.SetFilter` in a bean the reference depends on, built from an injected bean, and selected by `consumer.filter`; uses the starter's `*client.Client`, and shows why a direct-URL reference must be dialed after the peer listens |
| [`examples/config-center`](examples/config-center/) | a provider default supplied only by dubbo-go's config center (ZooKeeper): the service group is seeded into the center, reaches the server through the live instance options, and is visible in the exported URL; shows the boundary between `spring.dubbo.*` and dubbo-go config |
| [`examples/discovery-etcd`](examples/discovery-etcd/) | Triple + etcd discovery: provider and consumer are separate processes |
| [`examples/discovery-nacos`](examples/discovery-nacos/) | Triple + Nacos discovery: provider and consumer are separate processes; the consumer resolves by interface and group |
| [`examples/discovery-polaris`](examples/discovery-polaris/) | Triple + Polaris discovery: provider and consumer are separate processes |
| [`examples/jsonrpc`](examples/jsonrpc/) | the JSON-RPC protocol: plain structs marshalled as JSON, callable by any HTTP/JSON client; etcd discovery and a Go consumer |
| [`examples/observability-stack`](examples/observability-stack/) | Triple + etcd discovery with native `dubbogo.yaml` metrics (Prometheus format) and otel tracing (stdout exporter) plus JSON log files; two processes and batch calls, showing observability configuration alongside discovery (no external backend; real backend stacks live in `starter-otel/examples/observability-stack`) |
| [`examples/rest`](examples/rest/) | the REST protocol: a `RestServiceConfig` map pins methods to HTTP routes on both sides; etcd discovery and a consumer that never names the address |
| [`examples/multi-server-different-routes`](examples/multi-server-different-routes/) | ONE instance serving TWO servers on different protocols, each built by the `Server` bean named after its entry, with the tri protocol tuned in the native file; shows why different protocol kinds can coexist |
| [`examples/router`](examples/router/) | a condition router rule read from the config center: one method keeps working while another is routed to an empty set and fails; shows routing needs a registry, and why `consumer.retries: 0` matters |
| [`examples/stream`](examples/stream/) | Triple streaming in all three modes: server streaming `Count`, client streaming `Sum` and bidirectional `Talk`; the generated `MethodInfo` table dispatches each stream |
| [`examples/tls`](examples/tls/) | Triple over mutual TLS configured in a native `dubbogo.yaml` (`tls_config`); certificates are generated at startup, and a client without a certificate is rejected |
| [`examples/retry`](examples/retry/) | the default failover cluster and `client.WithRetries`: the same handler succeeds on the third attempt with retries=2 and fails on the first with retries=0 |
| [`examples/discovery-zookeeper`](examples/discovery-zookeeper/) | service discovery through ZooKeeper configured in a native `conf/dubbogo.yaml`; the consumer is built on the same injected instance (`consumer:` defaults apply) and resolves the interface and group with no address configured |
| [`examples/provider-filter`](examples/provider-filter/) | a custom provider filter registered by `extension.SetFilter` inside the `Server` bean, built from an injected bean, and selected by `provider.filter` in the native file; shows which plugin kinds can take dependencies and which must register from `init()` |
| [`examples/observability-config`](examples/observability-config/) | RPC metrics and spans configured in a native `dubbogo.yaml` (`metrics` + `otel.tracing`); the example asserts the Prometheus counters in-process, and `check.sh` asserts the flushed stdout span and the released ports |

## Lifecycle

A bad address, an unparsable config file or an error from the `Server` bean
fails at construction. `Run` serves after the readiness signal and cannot listen
early (dubbo-go has no listener injection point). With the `tri` protocol a bind
failure only logs from the driver and the server still reports ready (see
`KNOWN_ISSUES.md`); with `dubbo`/`grpc` a bind failure panics in the `Serve`
goroutine, which the starter recovers into a `Run` error.

dubbo-go's `*server.Server` has no `Stop`: `Serve` blocks on an unbounded
select, so `Stop` only closes `done` and lets `Run` return; Go-Spring finishes
shutdown and the listener is released when the process exits.

Go-Spring owns process signals and the shutdown sequence. Both the server and
the client are constructed with dubbo-go's internal signal handler turned off
(`ShutdownConfig.InternalSignal=false`, overriding `shutdown.internal-signal`
in dubbogo.yaml), so dubbo-go installs no signal handler and never calls
`os.Exit(0)`. The cost is that dubbo-go's drain steps (deregister from centers,
the default 3s+3s waits, RejectRequest, destroy protocols, trace flush
callbacks) do not run; a process that needs an exporter flush or cleanup calls
the dubbo-go callback it needs itself. Only `internal-signal` is changed; the
rest of the `shutdown:` block keeps the file's values.

## Limits worth knowing

- **At most one served server per protocol kind.** dubbo-go exports its internal
  health and reflection services into process-global maps keyed by the protocol
  kind, so a second served server on the same kind fails at startup with
  `service already defined`. Servers on different kinds (`tri` + `dubbo`) serve
  side by side.
- **Which file blocks actually take effect.** `protocols` and `provider` are
  forwarded to each server (`provider` explicitly, because dubbo-go's
  `Instance.NewServer` does not forward it); `consumer` is forwarded to each
  client. `application`, `registries`, `config-center`, `metadata-report`,
  `metrics`, `otel`, `tls_config`, `shutdown`, `logger`, `router` and `custom`
  are applied once when the instance is built. `profiles`,
  `event-dispatcher-type` and `cache_file` have no consumer in dubbo-go's
  code-first `Instance` API: they are accepted in the file but do nothing.
- **Provider/consumer config applies to the whole instance.** Per-server
  differentiation is the protocol kind, the registered services and the
  `server.Option`s the `Server` bean hands to `Assembly.NewServer`.
- **Routing needs a registry.** Condition routers read rules from the config
  center and filter registry invokers; a direct-dial URL has no directory.
  Consumer retries can hide a routing failure, so set `consumer.retries: 0`
  when observing routing.
- **Per-call timeout is overwritten.** `client.WithCallRequestTimeout` sets an
  invocation attachment, which Triple's `parseAttachments` replaces with the URL
  timeout; configure the timeout at the consumer level
  (`client.WithClientRequestTimeout`) instead.
- **The initial config-center fetch is not retried.** dubbo-go reads the center
  once while `dubbo.NewInstance` builds the instance; on failure it logs a
  warning, continues with the local file only and never re-reads the center. A
  Nacos 2.x client hits this when its gRPC channel is not ready — expose 9848
  (and 9849) and gate startup on a real config read, not on HTTP readiness.
  ZooKeeper does not have this race.
- **Two `name`s.** `application.name` in the native file is the dubbo
  application name; the `<name>` in `spring.dubbo.server.<name>` is the
  Go-Spring server name (`Server` bean `<name>`); the protocol config map is keyed
  by the `protocol` kind the entry names, not by `<name>`.
