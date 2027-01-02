# Go-Spring Starter Design Guide

[English](DESIGN.md) | [中文](DESIGN_CN.md)

Design constraints that every official Go-Spring starter follows — to keep the
family consistent and guide anyone adding a new starter. For the domain-based
catalog of what exists today, see [README.md](README.md).

A starter is an *integration module*: it wires one third-party service or
framework into the Go-Spring IoC container and server lifecycle, and nothing
more. Business logic, deployment scaffolding, and cross-starter abstractions do
not belong here.

## 1. Module Layout

- **One starter, one Go module.** Each starter owns its own module and dependency
  graph, so a Redis app never pulls in Kafka's transitive dependencies.
- **Package names are UpperCamelCase.** A starter name merges several words
  (`starter-discovery-nacos`); lower-case concatenation gives no word boundary, so
  the package is `StarterDiscoveryNacos` — a deliberate departure from Go's
  lower-case package convention. Initialisms stay upper-case
  (`StarterHTTPServer`, `StarterMQTT`); the import path is the directory name and
  is unaffected.
- **Component starters are the one importable kind.** A module under `starter/`
  that owns a third-party CONNECTION adapter shared by several capability
  starters (`starter-etcd`, `starter-nacos`, `starter-consul`, `starter-k8s`, ...
  for their config / discovery / governance / lock consumers) declares no `init()`, registers no bean, and is
  the one shape a leaf starter may import (besides an aggregator, §2.5). It carries the
  connection block (`Settings`) plus the client constructor and startup probe;
  capability policy — lease TTLs, document keys, probe switches — stays in the
  capability starter, which still owns and closes its own client.
- **Fixed file skeleton.** A starter directory contains `starter.go` (bean
  registration + lifecycle, including the `starter.Component(...)` declaration),
  `config.go` (the bound `Config` struct and any driver registry),
  `README.md` / `README_CN.md`, and an `examples/` directory holding one module per
  topic — `examples/basic` for the single one (or, when one starter
  has several examples, `examples/<topic>/` modules) that
  exists for smoke tests and integration only — no `build.sh` / `bootstrap.sh` /
  deployment scaffolding, only `check.sh` / `gen.sh` / source. Config-provider
  starters (§2.4) vary this: they have no `config.go` — connection parameters
  are parsed from the import source string, and their body is `starter.go` plus
  `watch.go` (`config-file` also has `file.go` / `configtree.go`); their smoke
  module is `examples/basic/`.
- **Every `init()` lives in `starter.go`.** Registration is the starter's entry
  point, so it must be readable in one place: no other file in the package
  declares an `init()`. A component is declared and registered there in one
  call, `starter.Component("name", ...)`, next to the bean registration. `gs-schema`
  reads the declaration statically and cross-checks it against the bindings;
  the actuator reads the registry at runtime. The per-capability files (`config.go`, `client.go`,
  `observe.go`, ...) hold types, constructors and helpers — the implementation —
  never a registration. A module with nothing to register (a pure library such
  as `starter-http/server`, or `starter-gorm`, whose registration runs from each
  dialect's own `starter.go`) simply has no `init()` at all.
- **Sub-packages follow the same rule.** A helper package the starter imports
  for its side effect — an exporter server under `starter-otel/metric`, a
  framework log bridge under `internal/logger` — exposes a plain `Register` /
  `Install` and `starter.go`'s `init()` calls it, instead of declaring an
  `init()` of its own. Importing such a package alone then does nothing, which
  is the point: the starter's registration is one readable list. The same holds
  for defaults a public sub-package owns: `starter-otel/trace` keeps its W3C
  propagator pair behind `RegisterDefaults`, which the starter calls — a caller
  that links the package without the starter root (that package's tests) calls
  it explicitly rather than getting the registration from a hidden `init()`.
- **Apache License header** on every source file (see
  [../LICENSE_HEADER](../LICENSE_HEADER)).
- **Every `examples/<topic>/` owns its own `go.mod`.** Every starter example is a standalone Go
  module (added to `go.work`), not a package within the starter module. Its module
  path follows the directory structure: `go-spring.org/<starter-name>/example`,
  or `go-spring.org/<starter-name>/examples/<topic>` for a starter with several
  examples (each topic is its own module with its own `check.sh` or
  `scripts/smoke-test.sh`). Internal deps resolve through `go.work`, never `require`.
- **Repo-wide module rules apply** (no root `go.mod`; one module per subproject;
  internal deps resolve through `go.work`, never `require`). These are owned by
  [../ARCHITECTURE.md §1](../ARCHITECTURE.md); adding a `require` on an in-workspace
  module sends `go mod tidy` to the proxy and 404s.

## 2. The Five Archetypes

Every starter falls into exactly one of five shapes. Its shape dictates its
lifecycle, its port behavior, and how the application consumes it.

### 2.1 Server starters (own a listener)

RPC (`grpc`, `kitex`, `thrift`, `dubbo`, ...) starters own a network listener
and plug into the Go-Spring server lifecycle by exporting a `gs.Server` bean.

Every server starter uses the `Server` bean seam (2026-12-19; the stdlib
`net/http` server included). The rules are the same for all of them, the table
below is the only thing that differs per family:

- **One seam.** The starter exports a `Server` interface — `Build(ctx, name
  string, config Config, runtime *inbound.Runtime) (*Instance, error)` — and
  the application supplies one `Server` bean per server, named after it: the
  entry key for a per-entry family (`spring.gin.api` → bean `api`), the family
  name for a single-instance family (`spring.kitex` → bean `kitex`). There is
  no selection key and no registered default: an entry without a `Server` bean
  of its own name fails construction. The bean owns the FULL assembly and
  returns the `Instance` ready to serve; the starter wraps it as the entry's
  `ServerStarter`, which is the `gs.Server` bean the lifecycle sees. The
  runtime is the inbound composition root, threaded the same way a client
  driver receives its `*outbound.Runtime`: injected and required, unused until
  a Server bean needs admission or server-side fault. Because `Server` is a
  bean type, it injects whatever the routes or services need.
- **Two shapes.** ADD: call `NewInstance(config)` — the standard assembly,
  which registers nothing of the application's — then mount routes, services
  and middleware on the `Instance` fields. REPLACE: call `NewInstance` with the
  family's native options where the table lists them, or build the `Instance`
  yourself; you own what the standard assembly would have done, while the
  lifecycle contract stays with the starter (`Run` binds before the ready
  signal, `Stop` drains).
- **`name` is OPAQUE** to a `Server` bean as it is to a client driver (§2.2):
  a server with different routes is another `Server` bean named after its own
  entry, never a branch on the name — `scripts/check-driver-name.sh` covers
  `server.go` in server starters and their examples too.
- **No built-in default server.** `spring/gs` registers none: a process
  with no server entry opens no port. The opt-in is code rather than an
  entry: `gs.ListenAndServe(addr, h)` (or `gs.Configure(...).ListenAndServe`)
  is `gs.Run` plus one stdlib `net/http` server — no `Server` bean, no
  property, no TLS or middleware; those are `starter-http/server`'s. The
  sub-packages of a multi-protocol framework share a module but nothing else
  — one flat key family per protocol, each with its own component, Config and
  Server interface.

| Family | Keys | Instances | gs.Server bean | Standard assembly (ADD) | REPLACE |
| --- | --- | --- | --- | --- | --- |
| `echo` | `spring.echo.<name>` | per entry | `echo.<name>` | `NewInstance(c)` → `Instance.Echo` | your own `&Instance{Echo, HTTPServer, TLSConfig}` |
| `gin` | `spring.gin.<name>` | per entry | `gin.<name>` | `NewInstance(c)` → `Instance.Engine` | your own `&Instance{Engine, HTTPServer, TLSConfig}` |
| `hertz` | `spring.hertz.<name>` | per entry | `hertz.<name>` | `NewInstance(c)` → `Instance.Hertz` | your own `&Instance{Hertz}` |
| `http-server` | `spring.http.<name>` | per entry | `http.<name>` | `NewInstance(c)` → `Instance.ServeMux`; middleware via `Instance.HTTPServer.Handler` | your own `&Instance{ServeMux, HTTPServer, TLSConfig}` |
| `thrift` | `spring.thrift.<name>` | per entry | `thrift.<name>` | `NewInstance(c)` validates the wire settings → set `Instance.Processor` | none: `NewServerStarter` builds the `TSimpleServer` from `Instance.Config` |
| `grpc-server` | `spring.grpc.<name>` | per entry | `grpc.<name>` | `NewInstance(c)` → `Instance.GRPC`; options from `Config.ServerOptions()` | your own `&Instance{Addr, GRPC}` with `grpc.NewServer(opts...)` |
| `dubbo` | `spring.dubbo.server.<name>` (instance: `spring.dubbo.global`) | per entry, one process-level instance | `dubbo.<name>` | inject the `*Assembly` bean → `Assembly.NewServer(name, c)` → `Instance.Native` | the same `Assembly.NewServer(name, c, opts...)` |
| `goframe-{http,tcp,ws}` | `spring.goframe-<proto>.<name>` | per entry | `<family>.<name>` | `NewInstance(c)` → `Instance.HTTP` / `.TCP` / `.WS` | build `&Instance{...}` yourself (all fields exported, `Addr` and the rest set by hand); grpc is the exception — its `Instance` wraps the grpcx server `NewInstance` builds |
| `goframe-grpc` | `spring.goframe-grpc.<name>` | per entry | `goframe-grpc.<name>` | `NewInstance(c)` → `Instance.GRPC` | `NewInstance(c, grpc.ServerOption...)`; base options from `Config.GrpcServerConfig()` |
| `kratos-{http,grpc,ws}` | `spring.kratos-<proto>.<name>` | per entry | `kratos-<proto>.<name>` | `NewInstance(c)` → `Instance.HTTP` / `.GRPC` / `.WS` | `NewInstance(c, kratos.Option...)` — registrar, metadata, start/stop hooks |
| `kitex` | `spring.kitex` | one per process | `kitex` | `NewInstance(c)` → `Instance.Server` | `NewInstance(c, server.Option...)`; base options from `Config.ServerOptions()` |
| `go-zero/rest` | `spring.go-zero-rest` | one per process | `go-zero-rest` | `NewInstance(c, shared)` → `Instance.REST`, `Instance.Name`; the bean injects `*service.ServiceConf` with `gs.TagArg("?")` when it wants one | `NewInstance(c, shared, rest.RunOption...)` |
| `go-zero/zrpc` | `spring.go-zero-zrpc` | one per process | `go-zero-zrpc` | `NewInstance(c, shared, nil)` — nothing registered | `NewInstance(c, shared, register ServiceRegistrar, grpc.ServerOption...)`: the `*grpc.Server` exists only at Start, so services are registered through the callback |
| `trpc` | `spring.trpc` | one per process | `trpc` | `NewInstance(c)` → the embedded `*server.Server` | `NewInstance(c, server.Option...)` on the native `trpc_go.yaml` |

The single-instance families (`kitex`, `trpc`, `go-zero/{rest,zrpc}`) keep
their flat prefix: a `gs.Module(gs.OnProperty("spring.<family>"))` binds the
flat `Config` and provides the server with `gs.TagArg("<family>")`; per-family
conditions are `OnProperty("spring.kitex")`, `OnProperty("spring.trpc")`,
`OnProperty("spring.go-zero-rest")` and `OnProperty("spring.go-zero-zrpc")`.
The per-entry `kratos-{http,grpc,ws}` protocols each activate on
`OnProperty("spring.kratos-<proto>")`. `trpc`
additionally gates the server bean on `gs.OnBean[Server]()` — a `Server` bean
is what makes the process a server, and a process that only calls contributes
nothing extra: the module loads the framework on `OnProperty("spring.trpc")`.

**Division of labor & shared storage backends (2026-12-14).** Go-Spring owns
process lifecycle (startup, readiness, graceful shutdown), DI wiring, and the
application config tree (`${spring.*}`); each wrapped RPC framework drives its
own kernel from its native config file (`dubbogo.yaml`, `trpc_go.yaml`, go-zero
`etc/*.yaml`). Both sides may share the same backing cluster (Nacos, Apollo,
Consul, Etcd, ZooKeeper, K8s) while isolating their own data by namespace /
group / key prefix — no field-level config mirror and no cross-framework
registry translation layer inside starters. Config platforms simply distribute
files (and may consume each starter's `schema.json` for `${spring.*}`
validation). Where cross-ecosystem HTTP discovery needs format translation
(e.g. a Go-Spring HTTP client calling an RPC framework's HTTP server over Etcd
or ZooKeeper), handle it at the platform layer (gateway, K8s Service, or
registry sync) so application processes stay agnostic. The same applies to
governance: `starter-governance-*` governs Go-Spring's own outbound clients and
business code from its own key/group on the shared backend, while wrapped RPC
frameworks keep their native governance; never translate Go-Spring governance
rules into framework-native rule formats (cross-ecosystem unification belongs to
the platform layer, or a thin interceptor wired in app/baseline code).

- **Each server binds its own port, and the port must be explicitly configured.** A server starter reads a distinct address from its own `Config` (e.g. `${spring.<family>.<name>}` → `addr`). No default value is set — the `addr` tag is written as `value:"${addr}"` with `expr:"$ != ''"`, so an entry that omits it fails at config bind. The module activates on family presence (`gs.OnProperty("spring.<family>")`); the server bean's only gate is that the entry exists. Two server starters in one process must not share a port; the application assigns non-conflicting addresses. The pprof server is the exception and uses a unified default port `:9981`.
- **Listen early, serve on the ready signal (with exceptions for upstreams that
  bind inside their own Serve or only offer a construction-time listener
  option: hertz, goframe grpc/tcp, kratos, non-TLS kitex, go-zero rest/zrpc,
  trpc, dubbo).** `Run(ctx, sig)` binds the
  listener immediately so a port conflict fails startup, then blocks on
  `<-sig.TriggerAndWait()` before `Serve`. This guarantees the socket is bound
  before Go-Spring reports readiness, but no traffic is served until all beans
  are wired.
- **Graceful shutdown in `Stop()`.** HTTP servers call `Shutdown`; RPC servers
  call `GracefulStop`.
- **The app owns routes, the starter owns the standard assembly.** The
  application supplies a `Server` bean that builds on the starter's
  `NewInstance` and mounts its routes, services and middleware; the starter
  contributes the listener, timeouts, TLS and the lifecycle. The `Server` bean
  is the seam, and the only one — construction-time options are work inside it.
- **A configured entry needs its `Server` bean.** The module activates on
  family presence (`gs.OnProperty("spring.<family>")`) and every bound entry
  produces a `gs.Server` bean, built through the `Server` bean named after the
  entry; an entry without one fails construction. The addr's `expr:"$ != ''"`
  still fails at bind when an entry omits it.
- **A non-listener long-running unit is still a `gs.Server`.** A message consumer, a
  callback server, or a poller that runs for the life of the process registers as a
  `gs.Server` so its `Stop` runs on shutdown — never a `gs.Runner`, whose `Run` must
  return quickly. When the wrapped library's own `Run` installs a signal handler,
  drive its `Start` and block on the context instead, so it cannot race Go-Spring's
  own shutdown. Upstreams with no way to turn theirs off (kratos's `App.Run`,
  go-zero's `core/proc` init, trpc's `Server.Serve`) are listed as exceptions, with the
  timing and cost in each module's README; kitex turns its off with
  `server.WithExitSignal`, and dubbo-go with `ShutdownConfig.InternalSignal=false`.
- **`Run` starts and blocks; `Stop` owns teardown.** `Run` must not defer-close the
  server's resources: canceling its loop context on return is fine, but channels,
  connections and clients are released only in `Stop`. Normal shutdown and
  ctx cancellation both converge on `Stop`; the pre-readiness error path gets no separate
  cleanup in `Run` — one lifecycle model beats a fallback on every path. The kernel calls
  `Stop` only after startup succeeded, exactly once per server, so `Stop` does not guard
  against re-entry; the pre-readiness failure path exits without
  calling it. So fields that `Run` assigns before the ready barrier (the `http.Server`,
  and the like) are always set when `Stop` runs, and `Stop` does not nil-check them.
- **A `Run` that returns nil without calling `sig.TriggerAndWait()` fails the
  startup.**
  A server reports by calling `<-sig.TriggerAndWait()`, and the application
  reports its own readiness only after every server has done so. When `Run`
  returns nil and the server has not called it, then the kernel fails the startup
  with an error that names the server's type, because a server that has
  returned is never going to serve. So a `Run` with nothing to serve returns a
  non-nil error that says why.
- **Operator-facing servers wait for the ready barrier too.** An operator or diagnostic
  server (actuator, pprof, admin-ui) is a `gs.Server` like any other and only starts
  serving after the ready signal; the port does not answer during startup, and a K8s
  `startupProbe` covers that window with its retry budget. They belong to the
  global/infrastructure archetype (§2.3).
- **Whether a config key is present is the activation test; default-off components
  have no `enabled` switch.** Writing the key turns the component on, removing it
  turns it off. A server starter's entry still must configure `addr` explicitly
  (`value:"${addr}" expr:"$ != ''"`), and the module gates on family prefix
  presence (`gs.OnProperty("spring.<framework>")`) — both are key-presence tests.
  - **Only default-on components carry an explicit switch.** A component active on
    import with no key to test (pprof, otel, cloud's scheduling) declares the switch
    in `Config` (`enabled` / `enable`, default `true`); setting it `false` opts out.
    pprof's registration condition is
    `gs.OnProperty("spring.pprof.enabled").HavingValue("true").MatchIfMissing()`, and
    the `Enabled` field in `Config` makes the key appear in the generated schema.
  - **Not applied** (do not force it): `websocket` / `websocket-coder` (infrastructure
    with no server of its own), `xxljob` (a named-instance family where the
    `instances` key is itself the opt-in), and `oauth2-authorization-server` (the other activation
    model, `enabled` defaulting off).
  - **A named-instance family (discovery's zookeeper/consul/etcd/nacos/k8s, ...)
    keeps a per-entry opt-out**: `Config`'s first field is `Enabled`
    (`${enabled:=true}`) and the `BindEach` callback opens with `if !c.Enabled {
    return nil }`; a required `servers`/`address` is still the entry condition. This
    is a per-entry switch to keep an entry's config while disabling it, not a
    module switch.
- **Two probes, two per-instance switches.** Field `Ping`
  (`value:"${ping:=false}"` — a construction-time connectivity probe, off by
  default so an unready backend cannot block boot) and field `Health`
  (`value:"${health:=true}"` — the `health.Indicator` readiness probe, on by
  default). Off-by-default `ping` is where the strong/weak dependency rule
  lands: strong dependencies explicitly set `ping=true` per instance so a
  misconfiguration surfaces at boot; weak dependencies keep the default off so an
  unready backend never blocks boot, and runtime health is answered by the
  default-on `Health` probe. Both are breaking key renames (no relaxed binding; an old key silently
  stops working). Exclusions: `asynq` / `xxljob` add only health, with no startup `ping`;
  `spring.<x>.server.health.enabled` is the
  server's own liveness route and is untouched. Shape exceptions: `starter-gorm`
  puts `Ping` / `Health` in `PoolSettings` with each dialect's `Config` anonymously
  embedding it; `starter-gateway` uses a property condition. `starter-gorm`
  implements the switch by disabling gorm's automatic ping and skipping the
  mysql/clickhouse construction-time version probes, so `ping=false` does not
  connect; `ping=true` runs one probe bounded by `ping-timeout`.

### 2.2 Client starters (driver mode + multi-instance)

Database, cache, and message-queue clients (`redigo`, `gorm-*`, `mongodb`,
`kafka`, `nats`, ...) connect *out* to an external service.

- **Multi-instance only, via `gs.Module`.** Client starters do
  **not** register a default singleton bean. They bind a
  `map[string]Config` under the prefix and register one named bean per entry.
  Reason: the default-singleton + multi-instance dual registration was
  error-prone and the conditional singleton semantics were opaque. The
  application selects an instance by name (`autowire:"a"`), and adding a second
  instance is a pure-config change.
- **Each client owns its connection pool (2026-12-30).** A client bean builds
  its own pool and never hands the process-global `http.DefaultTransport`, or
  any other shared pool, to its driver: each instance's settings then apply to
  that instance alone, and one instance's traffic, limits and shutdown leave
  the others alone. When the library underneath has a pool of its own, expose
  it through the shared `connpool.Settings` block (`pool.max-active`,
  `pool.max-idle`, `pool.max-lifetime`), as `s3`, `tdengine`, `iotdb`, `redigo`
  and `cloud/redis` do; map each field onto the library's own knob and say in
  the field's comment what it maps to. The upstream libraries work this way
  themselves: `database/sql` keeps the pool on each `*sql.DB`, the Kubernetes
  client builds a transport per config, and `elastic-transport-go` clones
  `http.DefaultTransport` per client. A starter that passes the global object
  in gives up the isolation the library had by default. Check: search a client
  starter for `http.DefaultTransport`; it may appear only as something being
  cloned, never as the transport handed to the driver. Exception:
  `starter-mongodb` uses the driver-native pool keys (`max-pool-size` /
  `min-pool-size` / `max-conn-idle-time`), because mongo v2 has no idle cap and
  `MaxLifetime` is not idle-time; a forced mapping would be a false promise.
- **Config namespace: one entry per instance; `backend` only when the user's
  contract is a capability.** A client family prefix holds `<family>.<name>`
  entries and nothing else. The shape is decided by **what application code
  injects**, not by how many implementations exist:

  - It injects a **concrete component type** (`*gredis.Client`,
    `*kgo.Client`, `*mongo.Client`) → the implementation is part of the user
    contract, so the prefix names the concrete component and there is no
    `backend` field. The prefix states what you got.
  - It injects a **capability type abstracted by go-spring** (`lock.Locker`,
    `batch.JobRepository`, the dialect-neutral `*gormcore.DB`) → the
    implementation is a runtime detail, so the prefix names the capability and
    each entry names its implementation with `backend`. This is the lock shape,
    and the same idea as Spring Boot's `spring.cache.type` /
    `spring.datasource.type`.
  - The abstraction exists but has **no configuration surface of its own**
    (`cache.Cache`, a 1:1 derived bean over a client) → do not open a new
    config family for it; configuration follows the client. Promote it to the
    capability shape only when it gains independent settings.

  The count never decides: a concrete prefix grows a second prefix
  (`spring.redis-<impl>`) when a second implementation appears, while a
  capability family keeps `backend` even with one implementation today (lock's
  `memory` is such a member). The move in the opposite direction — turning a
  concrete prefix into a capability namespace — is a **breaking config change**
  (`spring.redis` → `spring.redis.<name>.client=redigo`), so introduce the
  abstraction before users depend on the concrete prefix.

  **Concrete-component-prefixed family** (`spring.kafka`, `spring.nats`, ...):
  the prefix already names
  the implementation, so `backend` would only repeat it.

  ```
  spring.<family>.<name>.*   one instance; no backend field
  ```

  Gate on `gs.OnProperty("spring.<family>")` and bind every entry with
  `conf.BindEach(p, "${spring.<family>}", ...)`. Adding a second implementation
  means adding a second prefix (`spring.redis-<impl>`), not growing this table.

  **Capability-prefixed family** (`spring.lock`, `spring.redis`,
  `spring.gorm`, `spring.batch-repository`): the prefix names
  the capability, so the implementation is a value of the entry and one table is
  shared by several starters. `spring.redis` is the client-side case: callers
  inject the neutral `cloud/redis.Client`, so redigo is a backend
  (`spring.redis.<name>.backend=redigo`), next to lock, which consumes that same
  client. `spring.gorm` is the same shape over the dialect-neutral
  `*gormcore.DB` (`spring.gorm.<name>.backend=mysql|postgres|...`), one table
  shared by the five dialect starters.

  ```
  spring.<family>.<name>.backend=<impl>   required; the implementation that claims the entry
  spring.<family>.<name>.*                that instance's complete settings
  ```

  Gate on `gs.OnProperty("spring.<family>")` and bind with
  `conf.BindByBackend[Config](p, "${spring.<family>}", "<impl>")`. Only entries
  whose `backend` equals the starter's own value are bound against its schema;
  another backend's entry is never validated against it. A missing `backend` is
  a wiring error naming the entry. A `backend` that repeats the prefix
  (`spring.redis.<name>.backend=redigo`) is the anti-pattern to avoid.

  - **Members share the namespace and bean contract, not a config-key set.** A
    starter-level key exists only where that backend's own settings call for
    one; portable knobs stay on the capability's per-call `Option` (e.g.
    `lock.WithTTL`), so a key present in one backend and absent in another is a
    backend difference, not a missing feature to fill in. A local/dev stand-in
    (e.g. `lock-memory`) may deliberately mirror a production starter's keys
    for wiring parity; that is an exception, not the family's baseline.
  - **Every entry is configured in full in both shapes.** There is no
    family-wide `default` bucket and no `instances` level: a value shared across
    instances is a configuration-center concern (import the same document
    everywhere), not a binding rule. This also removes the reserved-word
    problem for a different reason than the old two-bucket model: the family
    level holds only user-chosen instance names, so any name stays legal. One
    narrow exception, introduced on `starter-cassandra` and now on every client
    family that has a Driver (2026-12-16): a family may declare **family-level
    selection keys** beside the entries — currently just `default-driver`. The
    starter hands `BindEach` a `flatten.WithoutMapKeys(p, prefix, keys)` view
    so the key is never listed, and it reaches the entries as the `driver`
    tag's default reference — the starter carries no code for it. `BindEach`
    takes a table with no entry as no entries, so a baseline that sets the key
    for every app does not fail the apps with no entry. A capability-prefixed
    family shared by
    several backends (`spring.messaging.publisher`, `spring.redis`) does NOT put
    the key in the shared table — one backend's starter cannot know another
    backend's keys to hide them — but on the implementation's own root,
    isolated: `${spring.kafka.producer.default-driver}`,
    `${spring.kafka.consumer.default-driver}`, `${spring.redigo.default-driver}`.
    Nothing is reserved there and no view is needed: the tag reference alone
    does it. A selection key is not a shared
    *value* (that stays a config-center concern); it answers "which
    implementation do the entries with no `driver` use", which a shared
    document cannot answer because it does not know an app's entries. The cost
    is one reserved name per key; it is accepted in exchange for an
    organization being able to say "all our clients use our driver" in one
    line (its baseline config) rather than on every entry. Do not grow this into
    a bucket: a second family-level key needs the same justification.
  - **A `driver` key is a bean name, not an implementation selector.** It
    selects a `Driver` bean by name and is bound as an ordinary Config field
    (`${driver:=}` — required, default empty; there is no `?` form). The
    starter registers its bundled `DefaultDriver` bean unconditionally. Empty
    means the single `Driver` bean in the container, which holds only while
    the bundled default is the only one; with several, an empty key is an
    ambiguity error naming the candidates — the starter never picks one. Before
    the empty rule, an empty key falls back to the family's `default-driver`
    (previous bullet), so precedence is entry `driver` > `default-driver` >
    single-bean rule, expressed as the entry tag's own default
    (`${driver:=${spring.<family>.default-driver:=}}` — the inner `:=` keeps the
    family key optional) so the binder resolves it and the starter carries no
    selection code. So an application that contributes a `Driver` names that
    bean and sets `driver` on the entries (or `default-driver` once). It does
    not decide which starter claims the entry.
  - **Bean name carries an implementation qualifier when the returned type is a
    replaceable seam.** The criterion is "**will this type have more than one
    implementation**", not "how many does it have now".

    A seam (a type under `cloud/` that is a neutral, wholesale-replaceable
    contract: `session.SessionStore`, `batch.JobRepository`,
    `discovery.Discovery`, `ratelimit.Provider`, `loadbalance.Provider`, ...; or a
    framework interface such as `gs.Server`) → **every implementation's bean
    name must carry the implementation name**, as `<impl>.<instance>` when the
    family has instances. Beans are keyed by (name, type), so a second
    implementation carrying an instance of the same name would register the same
    pair and the container would refuse to start. Gorm is a capability table
    (`spring.gorm.<name>.backend` partitions the entries), so a same-name entry
    can only be claimed by one dialect; the five dialect modules
    (`starter-gorm-mysql`, `-postgres`, `-sqlite`, `-sqlserver`, `-clickhouse`)
    therefore name their bean with the bare `<name>` (only the health indicator
    carries the qualifier, `gorm:<dialect>:<name>`). Discovery and session no
    longer qualify either: since 2026-12-09 they are capability tables
    (`spring.discovery.<name>.backend`, `spring.session.<name>.backend`) whose
    bean is the bare instance name.

    Not a seam (a type private to the starter, which no second implementation
    will claim, such as `*gredis.Client`) → the bare instance name is fine. And
    an "one constructor, one bean" implementation need not call `Name` at all:
    gs derives the default bean name from the constructor function's name
    (`gs_bean/bean.go`), which is already a natural qualifier — which is how the
    default traffic propagator bean lives. A server bean is per entry and always
    names itself `<family>.<name>`.

    The qualifier follows **what the implementation is**, not how many exist —
    gorm's bean was `mysql.default` back when mysql was its only dialect.
    Judging by count forces a rename of the first member the moment a second
    arrives, and that rename is triggered by someone else adding a starter,
    which is the hardest thing to anticipate.
  - **Where it applies.** The shape is for families whose direct children are
    *user-chosen* instance names. A family that owns its child namespace keeps its
    own shape: the discovery centers used to be `spring.discovery.<backend>.<name>`
    with the registration identity beside them. Since 2026-12-09 discovery has
    this shape too (`spring.discovery.<name>.backend=<impl>`), and the identity
    moved to its own table, `spring.registration.*` — a direct child of
    `spring.discovery` is always a center entry.
  - The invariant either way: **never let a user-chosen name share a level with a
    framework key.** The entry model satisfies it by construction — the family
    level holds nothing but instance entries. A family that needs framework-level
    settings beside its instances must not adopt this shape. A single-instance
    component (`spring.actuator`) keeps its keys directly under the property
    prefix because it has no instance names at all.
- **Address is required — fail fast.** A client must never silently fall back to
  `localhost`. Fields default to empty (`${addr:=}`). Single-field validation
  uses the `expr` tag (e.g. `expr:"$ != ''"` on a string, `expr:"len($) > 0"`
  on a slice), which fails at config-binding time. Cross-field rules ("addr OR
  service-name") go in the exported `Validate()` method (the `conf.Validator`
  binding hook), since `expr` cannot express cross-field constraints.
- **Driver pattern for pluggable backends.** A client exposes a `Driver`
  interface; `DefaultDriver` is registered unconditionally and the container is
  the driver directory — a company contributes its own with
  `gs.Provide(...).Name("corp").As[Driver]()` and selects it with the entry's
  `driver=corp` without forking the starter. Nothing is overridden: from then on
  an entry with an empty `driver` is an ambiguity error, not the bundled default. There is no package-level
  registry: naming a bean that does not exist fails startup. This is also the
  seam through which service discovery is injected (the driver builds the
  dialer). Optional capabilities go on *separate* interfaces (e.g. a cluster-capable
  driver's `ClusterDriver`) so existing custom drivers keep compiling.
- **The name a Driver receives is opaque.** Every `Driver` constructor takes
  `name string` — the config entry's map key (`spring.redis.<name>`) — as an
  argument, never as a `Config.Name` field (Config stays a pure projection of
  the entry's properties). A driver may use it for logs, errors and labels, and
  pass it down unchanged to what it builds (`gopool.NewPool(name, …)`,
  `NewCache(client, name, …)`); it must NOT branch on it — no
  `name == …`, no `switch name`, no indexing another config tree by it. There
  are exactly two outlets for a difference between instances: per-instance
  differences go through `Config`, picking another implementation goes through
  the entry's `${driver}` key. A `name` branch would be a third outlet that
  hard-codes configuration into the driver and silently stops matching the
  moment the entry is renamed; reading `spring.x.<name>.*` by name would make
  the driver a second owner of what `conf.BindEach` already bound. The
  contract is stated on every `Driver` interface and guarded by
  `scripts/check-driver-name.sh` (2026-12-16).
- **A Driver returns a concrete type, never an interface.** The signature is
  fixed, so a custom driver returns the same concrete type — it builds on
  `DefaultDriver`, changes what it needs on the result and returns it. Whatever
  a user may change is an **open field**; add a setter only when exposing the
  field has a real hazard (a coupled invariant, or concurrent reads and writes),
  not for hypothetical future validation. The framework's own layers (metrics,
  tracing) belong inside the concrete type / `DefaultDriver`, not wrapped around
  it at assembly: the assembly only fills instance information. A family's
  interface appears in exactly one place — `.As[...]()` at bean registration.
  Returning an interface at the Driver seam hides the concrete capabilities and
  takes the outermost layer away from the user.
  When the family owns a struct — `redis.Client`, `gopool.Pool` — the Driver
  returns that struct instead, and the framework's layers live in it, above the
  backend seam (`Terminal`) the driver supplies: the driver decides the
  backend and cannot skip what the family guarantees. `gopool.Pool` is a
  struct and not an interface because an interface method cannot take type
  parameters while a concrete type's method can (`Pool.SubmitValue[T]`).
  Exception: a third-party or stdlib
  interface with no concrete type to return (`pulsar.Client`,
  `http.RoundTripper`), where the driver owns the whole assembly.
- **A client starter whose component reaches out gets governance from its own imports.** No
  governance import is needed: each authority is registered by the package that
  **owns it** — `cloud/governance/dataplane/outbound/resilience` registers `*resilience.Manager`,
  `cloud/governance/dataplane/outbound/loadbalance` registers `*loadbalance.Manager`,
  `cloud/governance/dataplane/{outbound,inbound}/fault` registers `*clientfault.Manager` and
  `*serverfault.Manager`, and `cloud/discovery` registers
  `*discovery.Manager` — and a starter that injects one has necessarily imported
  that package for the type. Two composition roots are registered over exactly
  the authorities of their direction — `*outbound.Runtime` by
  `cloud/governance/dataplane/outbound`, `*inbound.Runtime` by
  `cloud/governance/dataplane/inbound` — so a client starter that imports the
  outbound one never drags the inbound authorities (and vice versa). Every
  direction's authorities are always in the container; a client injects
  the three it uses (resilience client, loadbalance, fault client) as
  REQUIRED (`gs.IndexArg(N, gs.TagArg(""))`), never as nullable (`"?"`). The beans
  are part of the client's contract — it is governable, observable and routable by
  construction — and with the rules document configuring nothing they behave
  exactly as before, so having them changes no default behaviour. Turning
  governance off is publishing a document that configures nothing (empty
  `client`/`server`, zero `Default`, no rules) — **not the absence of a bean**.
  The center's Source injection is OPTIONAL ("?"): a process that contributes no
  source is armed with an empty document and runs ungoverned, so the container is
  usable without a governance document; a source that IS configured still fails
  loudly in its own adapter (an unreadable rules file, an unreachable console).
  (Blank-import it in non-test code only; `gs.RunTest` forces every injection
  nullable via `spring.force-autowire-is-nullable`, which is gs's behaviour, not
  an exception to this rule.)
  The constructor wires them **at construction time**, as part of what the client
  *is* rather than as a step someone must remember: it takes the injected
  `*outbound.Runtime` and pins `exec = rt.ExecutorFor(system, label, picker, def)`
  (the discovery chain or static pool, and the label's baseline
  `resilience.TimeoutRetry`) before returning. `ExecutorFor` reads `rt.Resilience` and panics on a
  nil manager, so a client assembled outside the container without a resilience
  manager is an assembly error rather than a silent hole: the container always
  supplies the runtime, and there is no unmanaged/observe-only fallback.
- **A non-idempotent write or publish is never retried unless the instance opts in.** For the outbound clients that own write or publish operations — DB clients (mongodb, iotdb, gorm-*, neo4j, cassandra, redigo/redis) and message producers (kafka, nats, mqtt, rabbitmq, pulsar, rocketmq) — a governance `retry.*` rule only sets the retry schedule; it never authorizes repeating a non-idempotent operation. Writes and publishes run once by default (`chain.Operation.NoRetry`), and the one way to open retry is the instance-level boolean config key `retry-writes` (default false) — a statement that the caller makes the operation idempotent and owns the duplicate-side-effect guarantee. Operations that cannot safely repeat at all (statements inside a transaction, CAS, a Cassandra batch) stay no-retry regardless of `retry-writes`. Each writer documents which of its operations the key covers.
- **A component with nothing to protect emits its own signals.** The rule above is
  for a client of an external service; a component whose dependency lives in the
  same process is the exception, and there are two members: `starter-bigcache`
  (emits on its own) and `starter-ants` (emits `ants.*` metrics by delegating to
  the family package `cloud/gopool`'s Observer seam). A rate
  limit, breaker or retry has nothing to act on there — and a breaker tripped by a
  transient local failure (an oversized entry) would reject calls that would have
  hit, since the "shared downstream is down" premise does not hold. So bigcache
  injects no governance bean, `Driver.CreateClient` takes no
  `*outbound.Runtime`, and it does not route through the executor chain at all:
  it emits the same three signals itself — one span per call, the
  `bigcache.operation.total` counter plus the per-instance statistics gauges,
  and one access-log line per call. Its span still rides the span-attribute
  carrier, so a layer above it contributes its attributes with no cooperation
  from either side. This is the exception to
  the one-emitter rule below (bigcache emits on its own, ants delegates to the
  family Observer); `scripts/check-observability.sh` carries bigcache as a section
  of its own and ants in the delegate section, so neither fails every family's
  check nor drifts back onto the chain unnoticed.
- **Startup connection check is opt-in (`ping`).** Where the client library
  allows it, a single probe is bounded by a timeout (e.g. Redis `PING` with
  `DialTimeout`); whether it runs at construction is enabled explicitly per
  instance with `ping=true`, off by default so an unready backend cannot block
  boot. In `starter-gorm`, gorm's automatic ping is disabled and mysql/clickhouse
  skip their version probes, so the opt-in probe is the only connection made at
  construction; a deployment needing those drivers' version-derived migrator
  flags supplies its own Driver bean. Drivers whose client library connects
  during construction (e.g. cassandra's `gocql.NewSession`) record that honestly
  in their own documentation: `ping=false` does not skip that connection, and
  `ping=true` only adds one bounded probe on top of it. When the library offers a
  switch that turns a failed first connect into background reconnection (e.g.
  nats's `nats.RetryOnFailedConnect`), the starter enables it in its base
  options: construction still makes one synchronous dial bounded by
  `connect-timeout`, a failure no longer aborts boot, and the connection enters
  the reconnecting state, surfacing through the health probe and first use; with
  `ping=true` a connection that is not established fails the startup probe.
- **Every instance has a `Destroy`.** Each bean registers a destructor that
  `Close()`s the connection and stops any background goroutine or discovery
  watch behind it. Missing destroy hooks were a known gap and are now required.
- **One concern, one file — a standard client-starter skeleton.** A client
  starter splits its cross-cutting concerns across dedicated files rather than
  piling them into `config.go` / `starter.go`, so the wiring for each capability
  lives where a maintainer expects it:
  - `config.go` — the `Config` struct and the `Driver` interface.
    Connection-creation only.
  - `starter.go` — the `init()`-time `gs.Module` registration and
    the constructor (`newClient`) that assembles the bean.
  - `discovery.go` — the client-side service-discovery seam: an entry resolves its
    `${discovery}` label to a backend bean through `Runtime.Directory.Get` (see
    `cloud/discovery/addressing.go`), and the driver's entry asks
    `Runtime.UsesDiscovery(serviceName)` once; on yes, clients that share the
    governed load-balance chain call
    `Runtime.DiscoveryChain(ctx, system, c.Discovery, c.ServiceName, c.Scheme)`
    — or `Runtime.DiscoveryResolver` when the client only seeds addresses and
    routes by its own means — while http-client's transport assembles its own
    chain and builds the resolver with
    `discovery.NewResolver(ctx, backend, service, scheme)`; a missing
    service-name or mesh mode takes the direct-addressing branch instead. A `Resolver` is a pure snapshot function — no resources, no
    `Stop`, freshness lives inside the discovery backend bean — so nothing is
    cached per client and nothing is torn down on `Destroy`. The driver's
    per-backend dialer (which builds a
    round-robin `Chain` over the resolver and `Pick`s per
    connection) stays in `config.go` / `starter.go`; only the resolver build
    lives here. Every discovery-mode chain is built the same way: with a
    suspension `Tracker`, `Pick` paired with `Complete` at the dial site, and
    `lbMgr.Chain(resolver, entry label)` with the injected
    `*loadbalance.Manager` — so the entry's
    governance rule rebuilds the chain for `balancer` / `dial-failures` / `request-failures` / `suspend-for`,
    through the `loadbalance` manager rather than by importing the policy roots.
  - `client.go` — the assembled client and the resilience side of it: the
    executor the constructor pins on the client, the per-call routing into it,
    the `Close` Destroy hook, and any per-client protection seam (e.g. the
    mongodb starter's own dial-level seam, which is kept out of the base
    package because its semantics fit no other client).
  - `observe.go` — the operation declarations this starter hands the framework's
    single emitter (its `Metric` prefix, its bounded attrs, its unbounded detail,
    its access `LogTag`); the emitter itself lives in `cloud/governance/dataplane/outbound/resilience` (§3).
  - `health.go` — the health-indicator constructor when the probe has logic of
    its own (e.g. it calls a raw client), in the starter's root package (a
    single-function subpackage is not worth the import cost); a starter whose
    probe is just a public method such as `Ping` constructs the indicator
    inline in `starter.go`. Omitted by a starter whose component has nothing to
    probe (bigcache, §3).
  This split mirrors the concern boundary established across the ecosystem and is
  what every existing client starter (redigo, gorm-*, mongodb, elasticsearch,
  neo4j, ...) now follows — new starters should copy it verbatim. §4 checklist
  item 4 references this skeleton.
- **A transport fixed at construction gets a mutable indirection, and only the
  overload-sensitive path is guarded.** When the wrapped SDK fixes its transport or
  connector at construction, the starter installs a swappable holder and points it
  at its declaring-plus-resilience transport *after* construction — the declaring
  layer wraps the resilience one, never its base. A path the SDK already retries on
  a background goroutine stays unguarded, so protection is not counted twice.
- **Drain a library's error channel into the log.** When a wrapped library exposes
  an error channel, the starter drains it into the framework log rather than
  re-exporting it through the wrapper: a channel nobody drains eventually blocks the
  writer.
- **Put the guard where the library's seam is.** A `database/sql`-based client guards
  at the driver connection, so every caller — an ORM on the same pool included — is
  covered without a `Guarded*` helper. When a library exposes no interceptor and its
  send takes no ctx, the starter instruments through call-site seams: wrap the
  producer, run each consumed record through a helper, and let trace context ride
  the record headers.
- **A client whose library delivers a concrete type is hollowed into a chain.**
  When the wrapped library offers no hook/plugin point *and* hands back a
  concrete struct (bigcache, gocql, nats.go, go-mail, amqp091,
  franz-go, rocketmq-client-go), wrapping alone cannot modify behavior — so the
  starter's client embeds an `Inner*` interface (the command surface with ctx;
  a client-scoped chain also carries `Release() error`) and exports the raw
  instance as a read-only handle. The default chain is three layers with one
  capability each:
  the identity/observation layer (`Obs*` — only a client that emits its own
  per-call signals has one, e.g. bigcache; a governed client declares
  its `chain.Operation` in the governance layer), the governance layer
  (`Guard*`: runs the call under the resilience executor, which it builds, uses
  and closes inside the layer — only governed, RPC-style clients have one;
  bigcache's in-process cache has none), and the raw adapter (`Raw*`: discards
  the context the library never takes, does the wire call). Three rules keep it
  honest: (1) for a client-scoped chain, `Release` tears the chain down layer by
  layer: every layer releases its own resources and tears down the layer under
  it, and only the adapter closes the instance; the shell's `Close` (the gs
  destroy method) is the head's `Release()`. A per-call chain (cassandra's
  per-query / per-batch chain) has no `Release()` and no chain head: its layers
  hold nothing beyond the call, and the shell's `Close` closes the shared
  executor and session directly; (2) chain reorganization is wrap-head —
  `c.Inner = myLayer{c.Inner}` — the keys a layer rewrites are what the
  identity layer declares, and governance keeps protecting underneath; (3) the
  per-delivery consume path does NOT ride the chain: its pipeline (extract
  trace → declare → run under the executor) inverts the chain's outside-in
  composition, so it keeps a fused wrapper on the shell. Three proven shapes:
  a flat command surface (nats, mail), a builder whose chain rides
  each query (cassandra — per-call, no `Release`), and a server/registry entity
  with per-producer chains (rocketmq); where the bean used to be the raw client
  guarded through a
  package-level `sync.Map` registry (kafka, rabbitmq), the wrapper replaces
  both. If the library delivers an interface or a hook (gorm, mongodb,
  redigo, neo4j, pulsar, mqtt), do not hollow — wrapping the
  delivered interface already is this pattern's seam.
- **Messaging-driver convention.** One producer per publisher and one push consumer per
  subscriber. What a handler error does next follows the protocol's capability: rabbitmq,
  pulsar and rocketmq redeliver through the broker nack path; kafka relies on the consumer
  group offsets (only the contiguous-success prefix is committed, so a failed record and
  the records already handled after it on the same partition are redelivered on the next
  rebalance/restart); core NATS and MQTT have no application-level nack (MQTT 5 acks
  automatically), so a refusal or handler error is logged and the message is dropped, and a
  handler that needs retries owns them.
- **A process-wide driver bean serves every instance.** Because the `Driver` bean is
  process-wide, a custom driver delegates to the bundled default to keep per-instance
  behaviour. Wrapping a library that is itself process-wide (one client per process)
  makes the starter single-instance, overriding the multi-instance default.
- **Declarative clients ride code generation, not runtime reflection.**
- **Resilience wraps outside the load balancer.** Wrapping *inside* would let a retry
  reuse the endpoint the balancer already picked, so the round-tripper sits outside
  the `Pool` and every retry re-picks.
- **Client ownership splits by backend.** A backend whose store exposes no shared
  client owns and closes its own client on destroy; a backend that reuses the
  application's client closes nothing.
- **Each backend adapts the shared TTL knob to what its store accepts.**
- **A stateless client registers neither a health indicator nor a destroy hook.** A
  client that holds no connection has nothing to probe and nothing to close.
- **The driver's contract is one signature.** `CreateClient(ctx context.Context,
  name string, config Config, center *outbound.Runtime) (T, error)`, where `T` is the
  *module's exported client type* — the wrapper if there is one, the bare type if
  not. Usually it is a client; a module whose configured entry is not a client
  object returns its own exported resource type carrying `Close()` instead, and
  the starter registers that `Close` as the bean's destroy hook, never a separate
  close function returned beside `T` (http-client returns `*Transport`, the
  assembled `http.RoundTripper` whose `Close` releases its discovery watch and
  resilience executor). The instance name always travels after the ctx and before
  the Config; the driver decides whether it needs it, and it is never part of
  `Config`. A driver only builds: it does not register, does not probe (the
  starter constructor owns ping/health), and returns an identity-complete type,
  never a partial one.
- **`Config` is what the user writes; `Center` is what the container
  provides.** One declares, the other injects — never put a container bean into
  a `Config` field. `*outbound.Runtime` is the one object the container hands a
  client: it exposes `Resilience *resilience.Manager` / `Loadbalance
  *loadbalance.Manager` / `ClientFault *clientfault.Manager` / `Directory
  *discovery.Manager` (the directory a driver resolves its backend label against,
  via `Get`), plus `ExecutorFor(system, label, picker, def) chain.Executor`. A server-side
  driver takes `*inbound.Runtime` instead: `Admission`, `ServerFault`,
  `InboundFor(system, label)`. **`Resilience` is required**: `ExecutorFor` panics
  on a nil manager, so a hand-built client (an example, a test) must supply one
  — the container always does, and there is no unmanaged/observe-only fallback.
- **Construction is one phase, in the constructor — there is no `Init` hook.**
  `NewClient(raw, instanceName, serviceName, center)` pins the identity, installs
  the observe layer (which belongs to *what the client is* and needs no external
  input), and wires governance through `center` — all before it returns.
  Initialization is what happens the moment the object exists, which is the same
  moment as its creation. The probe (`c.client.Ping()` on the raw client, not a
  method invented for it) runs after assembly, and a failed probe must release
  the governance that was just installed.
- **Type hardening: no accessor back to the raw instance by default.** Where a
  client holds its bare client as an unexported field, `NewClient` is the only
  constructor, and an exported `Raw()` would be a hole silently bypassing
  observe and governance. The one exception is a wrapper-driven starter that
  writes its API by hand (`starter-mongodb`, `starter-neo4j`): the
  hand-written surface cannot cover the whole driver, so it offers a `Raw()`
  escape hatch, and its README states that whatever goes through `Raw()` is
  neither governed nor observed. An escape hatch counts only when the caller
  spells it out: `rows.Raw().Next()` escapes, `rows.Next(ctx)` does not.
  `Rows` in `starter-iotdb` is the same rule written another way: it embeds
  `*client.SessionDataSet` only to promote the typed getters that send no RPC,
  its own governed `Next` and `Close` shadow the embedded ones, and the
  embedded field is the escape hatch (`rows.SessionDataSet.Next()`).
- **Embed or unexported field — decide by where the instrumentation sits.**
  *Instrumentation in the wrapper's own methods* → hold the wrapped thing as an
  **unexported field** and write out the full wrapped API; *instrumentation
  inside the wrapped object* (the library's hook / transport / monitor /
  interceptor / connector) → the wrapper is only a holder, so **embed** it and
  forward nothing. Both costs are real and neither is "the" answer: embedding
  goes silently unreachable when the upstream library adds a method (a concrete
  type cannot carry a compile-time assertion the way an interface can);
  unexported fields cost boilerplate proportional to the wrapped method set.
  Known trap: redundant embedding shadows (embedding both `*T` and the `*S` that
  `T` itself embeds lets the shallower `*S` win; if the field is already exported,
  hand-writing `&Wrapper{T: raw}` leaves the shallower one nil → panic on access).
- **A driver bean is selected per instance by a Config field.** The entry's
  `driver` key binds into `Config.Driver` (`${driver:=}` everywhere: required,
  default empty) and the constructor's driver parameter is `gs.TagArg(c.Driver)`.
  The starter registers its bundled `DefaultDriver` bean unconditionally, so an
  empty value means the single `Driver` bean in the container — fine while the
  bundled default is the only one. Once the application contributes another
  `Driver` bean, an empty key is an ambiguity error naming the candidates: the
  container never picks on the user's behalf, so that application names its bean
  (`gs.Provide(...).Name("corp")`) and selects it with config —
  `spring.<component>.default-driver=corp` once (§2.2), or `driver=corp` on the
  instances built through it. A configured bean name that resolves to nothing
  fails startup.
  The model in one line: the module registers its implementation; the config
  selects which one is used.
- **A client that needs governance injects the required `*outbound.Runtime`.**
  Import `go-spring.org/cloud/governance/dataplane/outbound` (any client starter's
  import already pulls it in), then take an **injected, required**
  `*outbound.Runtime` (by type, no `"?"` / `IndexArg`) and read `rt.Resilience` /
  `rt.ClientFault` / `rt.LoadBalance` / `rt.Directory`. A server starter does the
  same with `*inbound.Runtime`. Turning governance off is publishing a document
  that configures nothing (still carrying one `spring.governance.*` key), not an
  absent bean; writing it nullable turns
  "forgot the import" into a silent downgrade. Keep `?` for exactly two cases:
  0..N collections (`[]*health.Indicator`, `Registries`, `Jobs`,
  `map[string]discovery.Discovery`, ... — `?` means an empty collection is legal,
  otherwise it is `no beans collected`) and 0..1 with a meaningful nil
  (`traffic.Propagator`, `ratelimit.Limiter`, gorm's `disc`). `gs.IndexArg`
  always takes two args: to drop nullability write `gs.IndexArg(N, gs.TagArg(""))`
  (`gs.IndexArg(N)` does not compile).
- **A multi-instance health indicator's `.Name` is globally unique across
  starters.** Provide it as `.Name(module-prefix + ":" + name)` (e.g. `"mongodb:" +
  name`). General rule: every bean that `.As[SharedInterface]()` must
  have a globally unique Name, and the lightest way is the module prefix.
- **dubbo has no config model any more (2026-12-08).** `starter-dubbo` is a plain server library: `Config{addr, name, protocol}`; registries, consumer references and everything else are dubbo-go native options the application passes to `NewServer` or its own client. The former `*Instance` tree, `RegisterService` / `RegisterReference` helpers and the consumer wrapper are gone.
- **dubbo regains a config model (2026-12-13), superseding the entry above.** `starter-dubbo` owns one process-level instance again: `spring.dubbo.global.config-file` names a native `dubbogo.yaml` whose `dubbo:` block is unmarshaled into dubbo-go's `InstanceOptions` — the file is the single owner of the application identity and RPC-level config — and each `spring.dubbo.server.<name>` entry (`addr` and `protocol` required) contributes one `gs.Server` bean named after the entry. A `Server` bean named after the entry (see §2.1) injects the exported `*Assembly` (the private instance bundle behind a one-method type), builds the server through `Assembly.NewServer(name, c)` and registers services on `Instance.Native`; the starter also provides the process-level `*client.Client` for typed references. Native `server.Option`s beyond the standard ones go through the same `Assembly.NewServer(name, c, opts...)`.
- **They open no listener.** A WebSocket starter contributes a
  `*websocket.Upgrader` / `*websocket.AcceptOptions`; the app upgrades
  connections on its existing HTTP server. This is why WebSocket lives apart from
  the server archetype.
- **The bean type is the seam.** Switching between two implementations of the
  same capability is a one-line blank-import change; see the shared-prefix rule
  in §3.
- **A filter or middleware supplies a wrapped mux.** The framework installs its
  default `*gs.HttpServeMux` under `OnMissingBean`, so a filter or middleware
  contributes by providing a mux that wraps it.
- **A JWT verifier never accepts HMAC for an asymmetric key source.**
- **A session cookie is always HttpOnly**, with no toggle.
- **Compiled Go has no refreshable-script-bean culture.** In-process dynamic logic
  belongs to middleware, CEL, or WASM, so a Lua filter starter is a gateway-edge
  tool rather than a general component.

### 2.3 Global / infrastructure starters

`otel` (observability core), `pprof` (diagnostics), `actuator` (ops probes and
introspection) and `admin-ui` (management dashboard) install process-wide
facilities or dedicated ops ports.

- **`starter-otel`** builds shared Tracer/Meter providers and installs them as
  OTel globals; client starters instrument against those globals so that when
  otel is absent the hooks are no-ops (zero-config opt-in).
- **`starter-pprof`** runs a *dedicated* HTTP server on its own port for runtime
  profiles, kept off the application's main port on purpose.
- **`starter-actuator`** exposes the K8s probes (`/healthz`, `/readyz`, `/startupz`)
  and `/info` introspection endpoints on a dedicated management port, and mounts
  `endpoint.Endpoint` beans contributed by other components (e.g. otel's
  `/metrics`); it is a `gs.Server` and waits for the readiness barrier before serving.
- **`starter-admin-ui`** owns its own management dashboard port and periodically
  polls a list of actuator instances to render an aggregated status; it is a
  `gs.Server` and likewise waits for the readiness barrier before serving.
- **`starter-governance-sentinel`** contributes one `ratelimit.Provider` bean
  that exports the rate-limit algorithm `sentinel:flow`, selected in a rule with
  `limiter: sentinel:flow`; it is an algorithm, not bound to one direction. No
  port, no keys of its own.
- **A global starter installs its globals during `gs.Module` setup and tears them
  down via `gs.RegisterStopper`.** Setup runs before any bean constructor; the
  stopper runs after every server has stopped and the container has closed.
- **Read-optimised snapshots: a single writer under an RWMutex.** Handlers copy the
  snapshot and never block on live work.
- **Cap each background sweep's context at its own interval**, so a wedged target
  cannot make consecutive sweeps overlap.

### 2.4 Config-provider starters (remote configuration center)

`starter-config-nacos`, `starter-config-etcd`, and `starter-config-consul`
integrate a remote configuration center (Nacos / etcd / Consul KV) so an
application can load configuration from it at startup and hot-reload at runtime.

- **Split by role, not by backend.** Nacos, Consul, and etcd are each *dual*
  backends — they serve both configuration and service discovery. These two are
  different integration points in Go-Spring, so they live in different starters:
  the **config** role is a config-provider starter (this archetype); the
  **discovery** role is client-side (`cloud/discovery`, §3) or framework-native.
  A config-provider starter does the config role and
  nothing else. The naming mirrors Spring Cloud Alibaba
  (`nacos-config` vs `nacos-discovery`).
- **It registers a provider and contributes one `refresh.Reporter` bean for
  `/refresh`, which is its only bean.** The seam is
  `conf.RegisterProvider(name, p)` called in `init()`, not `gs.Provide`. Apart
  from that reporter, a config-provider starter produces no injectable bean;
  the application just blank-imports it. This is why it registers `conf.RegisterProvider` in
  `init()` in `starter.go` (with `watch.go`, and no `config.go`). Register the controller object itself, never `ctrl.Load`
  as a method value: the runtime holds the registered provider and calls its
  `Close` once at shutdown, which is the only handle it has on the watchers and
  listeners.
- **The provider runs before the container exists.** `spring.config.import=`
  `[optional:]<name>:<host>:<port>/<key>?<query>` invokes the provider during
  `AppConfig.Refresh`, before any bean is wired. It therefore cannot inject a
  client bean — it builds its own client from the source string, and caches that
  client per connection tuple so repeated refreshes do not leak goroutines.
  Connection parameters (auth, namespace, format, ...) come from the source
  query string, not a bound `Config`.
- **Close stops what Load started, and a later Load re-arms.** `Load` runs at
  startup and on every refresh, `Close` runs once per application instance; a
  process can run several instances in sequence (`gs.RunTest`). So `Close`
  cancels the controller's watch generation, drops the cached clients and the
  dedup sets, and the next `Load` rebuilds them from scratch. Never let `Close`
  leave state that the next `Load` would trust.
- **Register the change listener unconditionally, not skipped by the
  `optional` early return.** Otherwise an app that starts before the key exists
  never registers a watch, and a later publish never triggers a reload.
  Backends that can seed a watch from the version they read (consul, etcd) read
  first and register with that version, closing the gap between the read and
  the registration; the others register first and read after. Dedup listeners
  per `(client, key)`.
- **At startup, distinguish a failed fetch from a missing or empty config;
  `optional` waives only the latter.** An unreachable backend, auth failure,
  timeout or server error is a fetch failure: startup fails whether or not the
  import is `optional:`. Only an object the backend explicitly reports as
  missing, or content read as empty, is skipped by `optional:`. Reason: when the
  config exists but cannot be read right now, treating it as empty starts the
  app on defaults and hides the failure until after startup. When the backend
  SDK folds the two causes into one error or one empty result (for example
  agollo's `MustStart`), the adapter asks the backend again to tell them apart.
- **Hot-reload reuses the framework refresh, via the process-level
  `gs.RefreshProperties(ctx)` facade.** The controller is no longer a bean: on a
  remote change the watch/listener calls `gs.RefreshProperties(ctx)` directly — a
  package-level facade mounted by the app from its most recent `Start`, meant
  exactly for out-of-container infrastructure (config providers, watch
  goroutines) that cannot use dependency injection. The call reloads every
  source (re-running the provider) and re-binds all `gs.Dync[T]` fields through
  the two-phase, atomic commit in `gs_dync`; before the app has started the
  facade returns an error, so a pre-start fire is a safe no-op. Bind live keys
  to `gs.Dync[T]`.
- **Content parsing reuses core readers.** Decode remote bytes with the
  `spring/conf/reader/{prop,yaml,toml,json}` `Read` functions keyed by a
  `format` query param, then `flatten.Flatten` before returning
  `map[string]string`.

### 2.5 Aggregator / profile starters (company baseline)

An aggregator starter re-bases go-spring onto one organization's conventions by
*composing* other starters and supplying defaults, not by re-implementing
anything. `starter-luohua` is the reference. It is a distinct archetype because
it imports and wires several existing starters rather than one third party —
single-concern still holds: the "third party" it integrates is the company
baseline (its identity, wire vocabulary, error catalog, standard drivers).

- **It wires seams, never private paths.** Every default it provides — a
  `security.TokenValidator` bean, an `i18n.MessageSource` catalog, a
  registered driver, a log context hook — goes through the public seam that
  capability already exposes (ARCHITECTURE §5: built-ins ride the same seams).
  If an aggregator default needs a private path to work, the seam — not the
  default — is wrong.
- **Defaults step aside.** A company default is provided with `gs.Provide` +
  `gs.OnMissingBean` / config gating so an application that brings its own
  identity / catalog / driver wins; the aggregator never adjudicates (a Driver
  is the config-selected kind: the company bean is named, and config decides —
  `spring.<family>.default-driver=corp` in the organization's baseline applies
  it to every entry at once, an entry's own `driver` overrides; families without
  `default-driver` take it on each entry).
- **Own config prefix, armed by config.** Bind under its own
  `${spring.<name>}` prefix (e.g. `spring.luohua`); arming is `gs.OnProperty`
  on the prefix, per-capability toggles inside. Importing it is inert until
  configured.
- **Body is a set of `gs.Module` blocks + `Register*` calls.** Each capability
  gets its own `gs.Module` (bound config → provide default / override) or a
  driver-registry registration in `init()`.
- **Layout mirrors one-concern-one-file.** Identity, propagation,
  observability, driver, i18n each live in their own file, named after the
  concern (§2.2's client skeleton convention).

## 3. Cross-Cutting Constraints

- **Reuse the upstream model; never build a parallel one.** A starter adapts
  the third-party library's own configuration and object model instead of
  introducing a second vocabulary. If a behavior can be expressed in
  configuration, expose no code extension point, and give each capability
  exactly one path. Before adding an abstraction, audit with the capability
  matrix that the component model can express every implementation
  (2026-12-12).
- **Config prefix follows the capability family.** A standalone client starter
  binds under its own `${spring.<name>}` prefix (`spring.redis` for the Redis
  client). A family with several interchangeable implementations shares one
  prefix and discriminates by the entry's `backend` field:
  `spring.lock.<name>.backend=redis`, and
  `spring.messaging.consumer.<name>.backend=kafka|nats|rabbitmq|rocketmq|pulsar|mqtt` (the producer
  side is the same with the `spring.messaging.publisher.<name>` prefix).
  Each starter claims only its own entries with `conf.BindByBackend`, so
  importing several implementations is safe, and the config key itself declares
  the technology choice.
- **Capabilities are selected independently; there is no platform profile.**
  A platform (Nacos, Polaris, Consul, etcd, Kubernetes, ...) is not a
  configuration unit. Config providers, discovery/registration backends, and
  governance rule sources are separate capability tables, and one application
  may point each at a different platform (`spring.config.import=nacos:...`,
  `spring.discovery.<name>.backend=consul`,
  `spring.governance.source.backend=etcd`). Do not add a `platform=<name>`
  switch (or an equivalent profile) that makes that choice atomic: the
  platforms do not expose the same capabilities (Apollo is config-only,
  Kubernetes has no registry write side, Istio has no config center), so such
  a profile either lies or accretes per-platform exceptions. A company-baseline
  aggregator (§2.5) may supply defaults across capabilities, but it must keep
  each capability on its own table/prefix and remain overridable per
  capability — never an atomic platform choice.
- **The platform is a config/registry/rule-document store, not an L7
  governance translator.** Use a platform for what it owns: configuration,
  service registration/discovery, and storage of the framework's own
  governance rule documents. Do not translate the platform's L7 policy model
  (Polaris routing/rate-limit/circuit-breaker rules, Sentinel flow rules,
  Istio/mesh route policy) into Go-Spring rules: those govern
  service-to-service traffic at the platform or proxy layer, while Go-Spring's
  rules govern the calls made by in-process clients (Redis, MySQL, HTTP/gRPC
  clients, messaging). Translating one into the other produces double
  governance and loses semantics that do not map. With a sidecar/mesh present,
  the mesh rule below already delegates discovery/LB to it — leave L7 there
  too. Framework-native integrations (Polaris SDK in an RPC framework, Sentinel
  in its own starter) stay with that framework or application; they do not
  become a translation layer inside `cloud/governance`.
- **Everything the framework reads lives under `spring.` — with one registered
  exception.** A key bound by a starter, a `cloud/` package, or the gs core
  carries the `spring.` root (`spring.messaging.*`,
  `spring.actuator.podinfo.labels-path`, `spring.profiles.active`). An
  application's **own** fields do not: they use a prefix of the application's
  choosing, never `spring.` — `spring.` means "the framework defined this key",
  so a starter that writes into it must earn the name, and an app that writes
  into it claims authority it does not have. The single exception is
  `logging.*`, read by `gs_app` *before* the container is refreshed: a log
  system that only took effect after wiring could not report a wiring failure,
  so it keeps its own top-level root. It is the only entry in
  `scripts/check-config-namespace.sh`'s `ALLOW_ROOTS`; adding one must be
  deliberate and recorded there and here. Keys derived from environment
  variables (`GS_POD_NAME` -> `pod.name`) are not configuration keys at all and
  are out of scope.
- **Fail-fast over silent defaults.** Required inputs (addresses, credentials,
  mode-specific fields) are validated at startup with a clear `errutil.Explain`
  message rather than defaulted to something that half-works.
- **A key a starter exposes must be enforced by the starter.** If the underlying
  driver ignores the request context or does not map a timeout setting, the
  starter supplies the guarantee instead of documenting the key as a no-op: map
  a positive timeout statically onto the driver's own knob when one exists
  (`connect-timeout` → gocql `ClusterConfig.ConnectTimeout`), and when a driver
  call cannot be cancelled, bound it on the starter's wall clock (run the call
  in the background and return when the deadline fires; document that the
  underlying call continues until its own timeout). A timeout or probe that
  returns late, or a key that does nothing, is a bug.
- **Defaults are ours to keep valid; explicit collisions are the user's.** A
  starter default must be valid for every entry with no user configuration.
  When the native library keys objects in a process-global namespace (goframe's
  `g.Server(name)` for http and ws), derive the default from the family and
  entry (`goframe-http.<entry>`) so two entries without a name never collapse
  into one object; do not add duplicate-name validation for names the user
  explicitly configured.
- **A write is never retried unless explicitly idempotent.** Adapters mark
  writes and batches `resilience.NoRetry` by default; only read-only calls and
  calls the caller marked idempotent keep the configured retry policy. CAS is
  never retried — a repeated CAS can report `applied=false` for a write that
  landed. An idempotency knob the adapter exposes must control the governance
  retry decision, not only set a driver field that is never read.
- **Production capabilities are part of the wrapper.** Health/readiness,
  startup connection validation, TLS, and destroy hooks are considered part of
  what a starter must provide, not optional extras. Two of them carry a
  per-instance switch: the startup connectivity probe (`ping`, off by default,
  so an unready backend cannot block boot) and the health indicator (`health`,
  on by default). The health indicator is for a component with an external
  dependency to probe; an in-process component with none (bigcache) contributes
  no indicator, because a probe that cannot fail is a constant term in an
  AND-aggregated readiness and carries no signal. TLS is a nested `TLSConfig`
  (`enabled` + cert/key/CA), off by default.
  - **A starter that owns the connection to a remote peer or listens on a port
    of its own offers the shared `tls` block (2026-12-31; the listen side since
    2027-01-01).** A private CA, a client certificate or an audit
    requirement is common in production. Without the block the only way out is
    to drop the starter's client and build one by hand, and the resilience,
    metrics and token handling that ride on that client go with it. When the
    SDK takes TLS only through its own options, the block is mapped into those
    options in one place, so that our keys stay the same when the SDK's names
    change. When the TLS is not ours to configure, the rule does not reach
    there. That is the case in four ways: the connection rides another
    starter's client, it rides a kubeconfig, the whole connection is handed to
    the framework's own configuration file through one key (trpc, dubbo,
    go-zero rest), or the SDK has no TLS at all. USAGE then names that,
    instead of leaving the reader to find out. Starters that already expose
    TLS under keys of their own are not migrated by this rule. To check, list
    the starters whose own code never mentions `security.TLSConfig` and
    confirm that each one is one of the four cases or one of those. The one
    exception on the listen side is pprof (2027-01-01): it offers no `tls`
    block, and its USAGE says so.
- **Shared helpers live in their natural homes, not in a starter-shared
  package.** The three concerns every starter touches - TLS config, health
  indicator construction, fail-fast validation - each have a single home
  decided by their nature, not by who consumes them:
  `cloud/security.TLSConfig` (config fields -> `*tls.Config`),
  `cloud/actuator/health.NewIndicator` (server for that package's
  `Indicator` interface), `stdlib/errutil.RequireField`/`RequireAny`
  (formatting sugar over `errutil.Explain`). Starters import these directly.
  `cloud/governance/controlplane/source.Parse` is the fourth: the rule-document parser is shared by
  the file/etc/nacos sources, so it sits with the model it produces rather
  than in one starter its siblings would have to reach into — the one place
  `cloud/` takes a `spring` import, which is accepted because the document
  format is the framework's.
  A *new* cross-cutting concern that no existing package currently owns is
  still inlined per-starter until a second home materializes - do not
  pre-emptively create a shared package for it.
- **Prefer framework-native registration and discovery; unify only where none
  exists.** The default is to use each framework's *own* registration and
  discovery mechanism rather than force a Go-Spring abstraction on top of it. A
  Go-Spring-provided unified capability is considered *only* for transports that
  have no native mechanism of their own. The reasoning: the RPC frameworks each
  ship an incompatible registration abstraction (kitex's `registry.Registry`,
  kratos's `registry.Registrar`, dubbo-go's config-only registries, go-zero's
  `discov.EtcdConf`, ...), so a Go-Spring `Registry` on top would just become a
  second translation layer bridging our abstraction into each framework's — the
  very coupling that makes "unify it" a net loss. Evaluation as of 2026-07-18:
  - *Have native registration + discovery — use theirs (opt-in):* `kitex`
    (`kitex-contrib/registry-etcd`), `kratos` (`kratos.Registrar`), `go-zero`
    (`discov.EtcdConf`), `goframe` (`gsvc`), `dubbo` (config registries), `trpc`
    (naming plugins). Since 2026-12-08 none of these starters wires it any more —
    the application passes the framework's own registry option to `NewServer`.
  - *No native provider registration — candidates if a real need appears:* plain
    gRPC (`starter-grpc`), Apache Thrift (`starter-thrift`), and plain HTTP web
    servers (gin/echo/hertz). Only these would justify a Go-Spring registration
    seam, and only when a concrete requirement lands.
- **Client-side discovery is already unified; provider registration is not.**
  Client starters resolve a `ServiceName` to live endpoints through
  `cloud/discovery` (a `Loader` built via the driver's dialer hook); this
  is generic across infrastructure clients. RPC *provider* registration stays
  framework-native per the principle above. When `ServiceName` is empty the
  client dials the address directly, unchanged. For examples of framework-native
  provider registration into consul/etcd/nacos/zookeeper/polaris, see the
  `naming-*` and `discovery-*` examples under `starter/*/examples/`.
- **An entry carrying both a fixed address and a `service-name` routes by the
  service name — one rule for every client family.** `service-name` is an
  addressing choice, not a label: set (outside mesh mode) it routes the entry
  through in-process discovery, the fixed address is ignored, and the starter
  warns so a leftover is visible; mesh mode reverses it (next bullet). The
  governance label follows the routing identity (`<system>:<service-name>` when
  set, else `<system>:<addr>`), so a rule keeps matching whichever arm serves
  the entry. The rule is stated once on `discovery.Addressing`. Until 2026-12-17
  http-client alone let `addr` pin a direct connection with `service-name` kept
  as a pure label; it was aligned to the family-wide rule for one answer.
- **Service-mesh mode is an ADDRESSING decision, resolved once by the
  composition root.** When a sidecar (Istio/Envoy, Linkerd) is injected it
  already does discovery and load balancing, so running the app's own on top
  double-balances and confuses locality/outlier logic. The process-global switch
  (`mesh.Enabled`, auto-detected from sidecar env vars by default; the
  `GS_MESH_MODE` env var — on/off/auto — overrides) is consulted in
  `Runtime.UsesDiscovery`; every client entry asks that one question at construction,
  `Runtime.UsesDiscovery(serviceName)`, and takes its discovery branch or its
  direct-addressing branch. Mesh wins: a configured `service-name` is ignored
  rather than treated as an error, and the entry dials its configured stable
  address (ClusterDNS name, fixed endpoint, or managed-DB endpoint). The
  discovery and load-balancing stack itself — `discovery.NewResolver`, the
  discovery backends, `loadbalance` — holds zero mesh references; inner
  resolver/pool helpers only ever run on the discovery branch. Flipping the
  switch off restores full client-side behavior.
- **Instance-level registration is per-starter; RPC-framework provider
  registration is not.** Do not conflate two different "registration" concerns.
  (1) Registering *this process* into an external registry
  (Nacos/Consul/Eureka/ZooKeeper) - the Spring Cloud `@EnableDiscoveryClient`
  direction - is a generic, transport-agnostic capability. Its publication
  lifecycle lives in `cloud/discovery`: `Server` is the one exported
  `gs.Server` that drives every configured center, and each
  `starter-discovery-<backend>` (etcd/nacos/consul/zookeeper) contributes a
  `Registry` - the protocol adapter for its own center. Swapping backends means
  swapping the starter.
  The one shared rule every discovery starter follows: **Register must
  self-renew** (TTL, heartbeat, or an ephemeral node) so that correctness never
  depends on `Deregister` being called - a process that crashes (SIGKILL, OOM)
  without deregistering must still be removed by the registry once its
  keep-alive goes silent; `Deregister` is only the prompt, graceful path for
  clean shutdown. (2) Registering an RPC framework's *services* stays
  framework-native per the bullet above. Neither is needed in pure Kubernetes,
  where the platform registers every Pod behind a Service (discover with
  `starter-discovery-k8s`); instance-level registration exists for VM /
  bare-metal / hybrid deployments. The registration core is a
  global/infrastructure archetype (§2.3): it exports a `gs.Server` that
  registers once the app is ready and deregisters on `PreStop`, so a rolling
  restart is lossless.
- **Observability is central-define, edge-bridge.** A client-side starter does
  not emit at all: it **declares** its operations for the framework's single
  emitter (the next bullet). A component that *does* emit writes through the OTel
  globals; a component that bridges a library's internal logs into go-spring
  `log` does it via a `SetLogger` hook, and must also add a go-spring
  `FileLogger` sink or the console output is lost.
- **The instrument set is shared; the observation is not.** A component resolves
  its instruments **once per process**, not once per instance: the OTel SDK keys
  an instrument by name/description/unit/kind and hands every later creation the
  first one, so a duplicate creation is a no-op that silently keeps the first
  description. Duplicating is therefore not the risk — **registering** is.
  - *A registration belongs to whoever holds the value.* An instance registers
    its own observation of a shared observable gauge, and the observer
    unregisters it in `PreStop` (before the instance is destroyed); a
    process-level value is registered once, by the component itself. A
    registration held anywhere else outlives its value — it reports a dead
    instance, and keeps it reachable.
  - *Register a gauge; never create it with a callback.*
    `metric.WithInt64Callback` applies a callback to the **first** creation of a
    descriptor only and drops every later one without an error. It is correct
    only while exactly one creation happens per process — a condition no call
    site can see, and whose violation shows up as a missing series rather than a
    failed boot. `RegisterCallback` is additive and reversible.
  - *Same name means the same descriptor.* Name, description and unit must match
    on every creation, or the later one is ignored together with its description.
    The mismatches that still exist are **registered, not licensed** — see
    `KNOWN_MULTI_DESC` in `scripts/check-observability.sh`: the RPC server
    family and the unmigrated HTTP server family (§3) and `messaging.client.connection.state_changes`
    (its three backends write the system name into the description).
  - *A tracer is never cached* in a struct field or a package variable: a
    captured `otel.Tracer` stops forwarding once the global provider is set
    again. Resolve it at the use site.
  - *State in an instrument set is membership at most* — which instances are
    live — never measurements. A shared observer that buffers data is a global
    data store with no owner to bound it.
- **Observation is two layers — a data granularity, not a second emission
  point.** One logical call yields a **call** record (total time, attempts plus
  backoff, final status, attempt count) and an **attempt** record per downstream
  try (what the downstream itself took). They measure different things: a
  downstream's latency is the downstream's property and a backoff is our
  policy's, so merging them yields the absurd "raising the backoff made the
  downstream slower". A call that succeeds on the first try reports equal numbers
  on both layers — two meanings, not a duplicate. An error a retry erased is
  never recorded as an error (OTel's rule): the call reports its final status.
- **Component observability follows one rule: same kind → same name, same
  instrument type, same completeness, and a name states the capability, not the
  implementation** (`db.client.operation.duration`, never
  `redis.command.duration`). The framework now has **one emitter**, on the
  resilience chain, and client-side starters feed it by **declaring** what each
  operation is — with the one exception of the in-process component above, which
  emits its own. A client starter declares
  a `chain.Operation` — built with `chain.DBOp` / `chain.MessagingOp` /
  `chain.HTTPOp` or as a literal — carrying its `Name`, its `Metric` prefix
  (`db.client`, `messaging.client`), its bounded `Attrs`, its unbounded `Detail`
  and its `LogTag`, and routes the call through the resilience executor. The observe layer
  (`cloud/observability/attrs/client.go`, in `wrappedClientExecutor.Execute`,
  composed around the executor by the governance center)
  emits from that declaration: the call span, `<prefix>.operation.duration`
  (call level, retries and backoff included), `<prefix>.attempt.duration`
  (attempt level, what the downstream itself took), `<prefix>.active_requests`
  (in-flight calls), the always-on `resilience.client.calls{status}`, and one
  access-log line per call.
  - **The emitter sits outside the retry loop**, which is why the attempt layer
    carries metrics only and no span: at that position a per-attempt span cannot
    be opened. Deliberate, not a gap.
  - **Turning governance off does not turn observation off.** The center wraps
    the pass-through handle too, so an inert document (configuring nothing)
    keeps every span, metric and access log and drops only the protection.
  - **Two independent observation planes.** The request plane (the observe
    packages) records what happened to one call and never reads governance state;
    each governance organ publishes its own state (breaker, rate budget,
    bulkhead) from its own package through observable instruments. The two are
    composed in exactly one place, the runtime composition root
    (`Runtime.ExecutorFor` / `Runtime.InboundFor`), which stacks
    `fault(observe(resilience))` without any cross-layer state contract.
  - **`Attrs` must be bounded**: every attribute there becomes a metric label,
    a span attribute and a log field, so an unbounded value (a cache key, a
    subject) would multiply the series without bound. **`Detail` may be
    unbounded** — a key, a statement, a URL path, a subject — and reaches the
    span and the log but never a metric label.
  - **The emitter reads the operation at `Execute` entry**, so a declaration
    made *inside* the executor is read by nobody: a transport whose hook sits
    below the resilience round tripper (see `starter-s3`) declares outside it.
  - **Log levelling is the emitter's**: failure at Warn, a success carrying
    `Detail` at Debug (lazy), a success carrying none at Info.
  - **Retry is governance-only**: a client cannot ask for retry in its own code,
    so an operation whose repeat is a second side effect rather than a second
    attempt — sending mail, publishing a message, handling a consumed record — is
    protected by the governance document simply not declaring a schedule for its
    label. Whoever configures the document owns the safety of what it declares.
    When the client library retries internally and has no per-client switch, the
    starter turns it into one attempt at assembly (e.g. `starter-s3` sets
    minio-go's package-level `minio.MaxRetry` to 1) and records in the module
    documentation that the setting is process-wide and what it affects.
  Three principles bound the rule, and dropping any one bends it:
  - *Completeness is the emitter's obligation, discharged once.* The signals —
    a span, a duration metric, an in-flight gauge, and one access-log line per
    call — used to be a per-component checklist; they are now asserted once, at
    the one emitter, and hold for every client that declares. A client-side
    starter's completeness is therefore its **declaration**: a client that fails
    to declare, or that re-builds a signal the emitter already owns (its own
    `otel.Tracer`, its own duration/in-flight instrument), is the defect. A
    result dimension that cannot tell success from failure is still a defect; the
    emitter's is the `status` label.
  - *Commonality moved with completeness.* Same-kind-same-name still holds, but
    the names are now produced by the emitter from the declared prefix, so the
    members of a family (interchangeable backends behind one capability) agree by
    **declaring the same `Metric` prefix and the same bounded attribute keys**.
    That is what lets a backend be swapped without rewriting every dashboard,
    alert and query against it.
  - *Flexibility* — a component-specific key is allowed. Nothing is a violation
    merely for differing from its neighbours.
  - *Two tiers, because a shared name is only meaningful for a shared meaning.*
    `status` (`ok`/`error`), `rpc.method` and `duration_ms` mean exactly the same
    thing in every RPC backend, so they must share one name — they are the only
    thing a cross-framework query can join on. A transport-specific code
    (`rpc.grpc.status_code`, `rpc.thrift.status_code`) carries a different value
    vocabulary per backend, so forcing one name there would put two meanings
    under one key — worse than two names. The same split applies to HTTP: the
    shared axis is `status`, the detail is `http.response.status_code`.
    The client emitter follows the same rule: `status` is `ok`/`error` like
    everywhere else, and **`resilience.error_type`** carries the call's one
    outcome word — a verdict the chain made (`rate_limited`,
    `circuit_open`, `bulkhead_full`, `retry_exceeded`, `no_endpoints`, `call_timeout`), or
    `connect_failed` / `resource_exhausted` / `context_canceled` / `unknown`. It is absent only on success, so a failed call is
    always attributable. Putting those words in `status` would have made the one
    key two vocabularies, which is exactly the failure this tier exists to
    prevent.
  - *Logs must join metrics.* An identity key in a log line must exist under the
    same name as an attribute (span attribute or metric label), or a failing
    metric cannot be traced to the line that explains it. Duration keys (ending
    in `_ms`) and `error` are the line's own payload, not identity. The rule is
    about the line that explains the component's *own* signals; the component's
    ordinary application log (written under `log.TagAppDef`) is not one of these.
  The per-family key lists are mechanical and live in
  `scripts/check-observability.sh`, which is the enforcement — a family rule
  lists what every member must have, and anything outside that list is left
  alone. Its sections, and the gaps that are registered rather than closed:
  - *families* — DB and messaging. A member **declares** (the family's `Metric`
    prefix and the family's bounded attribute keys, through its
    `chain.Operation`) and routes the call through the executor (the messaging
    consumer side through `InboundFor` + `MessagingServerOp`, with a fixed
    Consumer span kind); the rule checks that declaration and that the member has
    not gone back to building its own span (`otel.Tracer`) or its own
    duration/in-flight instrument. The messaging producer side constructs its
    declaration through `chain.MessagingOp` and must carry the Producer span kind
    for its direction. The RPC family is **not migrated** — its members still
    self-build their spans and instruments and are checked as before.
  - *observability-only* — components **unfriendly to the executor seam**, which
    must not be forced through it and are allowed to implement observability
    alone: the HTTP server family, webhook (emits on its own without the
    executor), and the clients with no per-call hook at all (`starter-bigcache`,
    in-process with nothing to protect). `starter-mongodb`'s driver has no
    per-command hook, but the starter wraps each command into `chain.DBOp` and
    `ExecutorFor`, so it belongs to the declarative DB family, not here. They
    declare no operation for the emitter and route nothing through an executor:
    each holds its own observer — `observability.NewOperationObserver` outbound,
    `observability.NewServerObserver` inbound — which emits the SAME span, metric
    names, labels and access log the executor path emits, and applies **no
    governance** (no rate limit, breaker, retry, timeout or bulkhead).
    Everything else is observability only. The checker classifies the members and
    this round writes no criterion for them — the signals they must carry are the
    emitter's vocabulary, asserted where the emitter is. A member whose metric or span is emitted by a third-party library is
    registered with an access-point evidence regex (checked against
    comment-stripped source, so deleting the wiring but keeping the comment still
    fails); the per-call third-party spans that
    elasticsearch (`ElasticsearchOpenTelemetry`) used to enable are gone — they duplicated the
    call-level span the emitter now opens. Third-party *non* per-call telemetry
    (kotel's client/connection metrics, third-party pool metrics) is still left
    alone.
  - *emitter* — the single emission point is checked once for the completeness
    above: the call span, `<prefix>.operation.duration`,
    `<prefix>.attempt.duration`, `<prefix>.active_requests`, the always-on
    `resilience.client.calls{status}`, one access-log line per call at the right
    level, and the `Detail` kept out of the metric labels.
  - *baseline* — self-built instrumentation with no interchangeable siblings
    (`gateway`): completeness and joinability only; commonality has
    nothing to bind them to.
  - *delegation* — signals come wholly from a shared layer (`http-client`,
    `oauth2-client`, the four `lock` backends, the three `transaction` backends,
    the config providers, the discovery backends); what is checked is that the wiring is
    still there.
  - *forward list* — components that must be instrumented. The model discovers
    members by the signals they already carry, so a component that was never
    instrumented is invisible to it; this list is what makes "should have been
    done and was not" visible.
  - *wrapper-driven declarative DB* — `starter-mongodb`'s driver offers no
    per-command execute hook (only a `CommandMonitor`, an observer that cannot
    gate), so the starter wraps each command in `GuardCall`: every command
    declares `chain.DBOp` and goes through `ExecutorFor` (`Raw()` bypasses
    governance by design), Cursor getMore is governed too, and writes and
    transactions use `NoRetry`; the dialer only handles discovery selection.
    `starter-oauth2-client` logs every call through the same resilience layer as
    `starter-http/client` (it reaches that layer via the injected `*outbound.Runtime`
    and installs it with `resilience.NewRoundTripper` twice: once on the provider's
    endpoint client, once on each registration's business transport). The oauth2
    library reaches the token endpoint through the provider client it reads from the
    context (`oauth2.HTTPClient`), so token exchanges are governed and logged like any
    other call — since 2026-12-14; before that they bypassed the round tripper;
    kitex's and kratos's duration metrics carry no `status` dimension because the
    libraries emit them; `cloud/experimental/transaction` emits spans only (its
    `Observer` is the whole-path-replacement seam that §1.5 keeps as-is, so the
    framework does not prescribe the other two signals for it);
    the property-refresh funnel (`conf.Refresh`) is the one place
    that both emits metrics and logs the refresh outcome — callers log only
    their backend events, so the funnel owns the "was the fleet refreshed"
    log line (the module that knows the subject owns the log).
  - *connection state* — `messaging.client.connection.state_changes` is emitted
    only by the members whose client library exposes connection-state callbacks
    (mqtt, nats, rabbitmq). It is deliberately not part of the messaging family's
    shared list: requiring it of a library that has no such callback could only
    produce fabricated data. The checker holds the registered list and fails if a
    registered member stops emitting it, or if an unregistered member starts.
- **Discovery backends report at their own seams, through their own observer.**
  Each configured block builds one `discovery.Observer` at construction — from
  its backend name and its block name — and reports through its methods
  (`RegisterAttempt`, `DeregisterAttempt`, `WeightChange`, `Synced`), passing
  `discovery.ReasonSelfHeal` for a background re-registration; the block closes
  the observer in `PreStop`, which drops its gauges. The observer is a
  layer the block owns, so the state behind those gauges lives exactly as long
  as the block: two blocks in one process cannot contaminate each other, and
  nothing is left to reset between tests. Report where BOTH the initial publish
  and the self-healing path funnel through (etcd `publish`, both zookeeper
  `Register` and `reRegisterAll`, consul `upsert`), not around the `registration.Registry`
  interface: the self-heal path never crosses that interface, and it is the one
  that leaves an instance serving while no longer discoverable. A Nacos ephemeral
instance is re-registered by the SDK after it reconnects, without calling back
into the starter, so the funnel only sees the initial registration there and
`reason=self_heal` never occurs on that backend. The metric and
  span definitions live once in `cloud/discovery/observe.go` — backends never
  name an instrument themselves.
  A **discovery-only** backend of this family (`starter-discovery-k8s`, where the
  platform registers Pods for you) has no such seam to report at: it builds the
  same observer and reports `Synced` on both sync outcomes, and emits none of the
  three registrar operations. Registered as an exception in
  `scripts/check-observability.sh` (its discovery section).
  The log lines around those operations belong to the backend, so each one
  writes its fields out. **A line that explains a discovery metric or span must
  carry all of these, under exactly these names, or it does not join it:**

  | Field | Value |
  |---|---|
  | `system` | the backend name (`etcd`, `nacos`, ...) — take it from `Observer.System()`, the same value the metric's own `system` attribute carries |
  | `center` | the configured block (`${spring.discovery.<name>}`) — from `Observer.Center()`. One process publishes the same service into every configured center, so without this the readings of two clusters are one indistinguishable series |
  | `service` | the name being registered or synced |
  | `operation` | `register` / `deregister` / `update_weight` / `sync` |
  | `reason` | `initial` / `self_heal` — registration only |
  | `status` | `ok` / `failed`, taken from `discovery.StatusOf(err)` — the vocabulary is not the `error` other families use, which is exactly why the value comes from the function rather than from hand |
  | `error` | the error itself, via `log.Err` |

  The caller supplies its own message and its own detail (the key, the action
  taken); the fields above cover only what identifies the operation, which is
  what the join needs.
- **No package-global registry for a live implementation.** `cloud/lock`
  deliberately keeps no string driver registry (unlike discovery and resilience): a
  lock needs a live backend handle, so the backend is chosen by which starter is
  blank-imported. More generally, a live, config-derived implementation is never
  registered into a package-global map — globals are wrong across tests and
  restarts.
- **Starters are independently versioned and never depend on each other** — with
  two named exceptions: an aggregator (§2.5) composes starters by design, and a
  capability starter may import a COMPONENT starter (§1) for its connection
  adapter. A second starter of the same capability re-implements the proven
  pattern rather than importing its sibling, and distributed-transaction
  patterns ship as separate starters, never one merged abstraction.
- **More than two wire behaviours means a TLS mode enum.** When a protocol has more
  than two wire behaviours (SMTP: STARTTLS / implicit TLS / plaintext), TLS config
  is a mode enum, not the ecosystem's `enabled` plus cert pair.
- **No startup probe when the only universal probe would have a side effect.** When
  a real POST is the only probe available, ship no probe at all — a boot-time junk
  call is worse than a first-send error.
- **Bind an aggregate struct with field-level `value:"..."` tags**, never
  `gs.TagArg("${prefix}")`.
- **Every `gs.Server` bean must be `.Name(...)`d** — the container registers no
  default server, and server beans are keyed by (name, type), so unnamed ones collide.
- **A `gs.Dync[map]` default must be empty**, never a non-empty map literal.
- **Prefer owning a small protocol with the stdlib over depending on a dormant
  SDK**, and ship a self-contained mock-server example when the official counterpart
  service needs heavy orchestration.
- **A zero-dependency capability package exposes a plain Observer/callback seam.**
  A `cloud/` capability package must not depend on a concrete backend; the OTel span
  helpers live in the starter layer, not the neutral foundation.
- **A capability's default in-memory store rides `gs.OnMissingBean`**, so a
  durable-store starter displaces it for every consumer with no business-code
  change.
- **A struct field name is never a bare generic word** (`name`, `service`, `key`),
  especially when a near-synonym sibling sits in the same struct — it must carry a
  semantic direction. The legal vocabulary, uniform across starters: the instance
  name (the `instances` map key) is `instanceName`; the derived governance label
  (the result of `label.ServiceLabel(...)`) is `serviceLabel`. `serviceName`
  stays as-is — it mirrors the config key `service-name` and is a config-field name,
  not part of this vocabulary. Split singular/plural collisions: `Manager.driver`
  (the selected backend) becomes `driverName`, distinct from `drivers` (the backend
  directory map). A name that does not match its use is fixed (e.g. a snapshot
  signature field literally named `key` becomes `snapshotKey`). Explicitly **not** renamed: the `service` inside
  `cloud/governance/dataplane/outbound/resilience|fault`, `starter-governance-sentinel`, and
  `starter-luohua` — there `service` is the parameter name of the
  `NewExecutor(service string, ...)` contract itself. Do not paper over a
  bare name with a comment.
- **`func init()` sits at the top of a starter file, immediately after the import
  block** — no `type` / `var` / `const` / `func` declarations may precede it. This
  applies to `starter/**/starter.go` (and any file that registers beans) and to
  cloud-side `starter.go`; it does **not** apply to an example `main.go`, generated
  `pb.go`, or non-starter internal packages (`log`, `conf`, ...).
- **A starter's registration lives in the starter file; only its construction is
  shared.** The whole registration process — `gs.Module` + `conf.BindByBackend` +
  `r.Provide` + `IndexArg` + bean naming + `health.Indicator` — must be written out
  in the starter, never hidden behind a generic helper; only the *construction*
  (open, observe, governance, closer rollback, ping) may be extracted into a
  non-generic shared function. The divide: the registration/DI part sinks into the
  starter, the construction part may live in a shared package — copy the ~25 lines
  of boilerplate if need be.
- **A config struct bound by `conf.BindByBackend` / `gs.ValueArg` carries config values
  only.** Every field has a `value:` tag; a runtime-resolved bean (a Discovery
  backend, Registry, Client, Executor) is never smuggled in an unexported field as
  a conveyor belt — it is passed as an explicit parameter to the extension-point
  function (`Driver.CreateClient` / `Dialect.Build` / `NewPool`). The scan signal
  is a field in a config struct with no tag (a pure scalar derived from config,
  such as gorm-mysql's `tlsParam`, is not a dependency and may stay).
- **Config keys match exactly — no relaxed binding.** No kebab/camel/underscore
  interchange in binding or `OnProperty`; never normalize case or separators.
- **A wrapper bean's field-injection tag is a top-level absolute property
  reference**: `value:"${resilience:=}"` resolves top-level `resilience.*`,
  `value:"${fault:=}"` top-level `fault.*` — **no** instance prefix, shared across
  instances. Only the ctor's base `Config` bound through `conf.BindByBackend` carries the
  instance prefix. The several binding paths (wrapper-bean field injection =
  absolute, `BindByBackend` ctor `Config` = instance-prefixed) have different semantics
  for the same-looking key — the criterion is the binding path, not the key name.
- **`gs.OnProperty("spring.X")` is a prefix/branch check**: any `spring.X.*` present
  matches. When a module binds the entries under `spring.X` as a map, do not
  leave an orphan top-level `spring.X.<leaf>` key — the leaf would be read as
  a bean name.
- **No-op optional extension points use nullable injection (`gs.TagArg("?")`)**,
  not a no-op default bean with `gs.OnMissingBean`. Reserve `gs.OnMissingBean`
  for replaceable capabilities that have a real default implementation
  (`NewOTelObserver`, `MemoryStore`, default `Locker` / `MessageSource`).
- **No redundant `.Caller(1)`.** Never chain `.Caller(1)` on `gs.Provide` /
  `r.Provide` called directly inside `init()`, `main()`, or a `gs.Module`
  callback; `.Caller(1)` is only for registration helpers that wrap `Provide`.
- **Framework and starter beans carry an explicit `.Name(...)`.** Give every
  bean registered by `spring/` or `starter/` a stable semantic name
  (`<component>` or `<component>.<role>`) instead of falling back to an
  unexported constructor name or `init.func1`. Application-level singletons may
  omit names.
- **Export constructors whose signature is all exported types.** A constructor
  such as `NewServer(c Config) (*Server, error)`
  should be exported; keep it unexported only when its signature mentions a
  private type (e.g. `starter-dubbo`'s `*instanceBundle`).
- **`starter.Kind(...)` is required — no default.** Multi-backend capability
  families declare the family name (`discovery`, `lock`, `messaging`, `gorm`);
  standalone components declare `Kind == Name`. Requiring it prevents a new
  backend from silently drifting out of its family.
- **Log fields on the context are allowed, but never duplicated**:
  `log.WithFields(ctx, ...)` is permitted; a single log line must not repeat a
  field name, and an orphan context with no caller-provided ctx uses
  `log.RootFields()`.

## 4. Adding a New Starter — Checklist

1. Pick the archetype (§2); it fixes your lifecycle and port behavior.
2. Own module, standard file skeleton, license headers.
3. Choose the config prefix — use a unique `${spring.<name>}` prefix that
   identifies *this* implementation. If you are a second implementation of an
   existing capability, pick `<capability>-<impl>` (e.g. `spring.redis-<impl>`),
   do not reuse the existing prefix. The `spring.` root is not optional (§3);
   `scripts/check-config-namespace.sh` enforces it at every binding site.
4. Client? → multi-instance via `gs.Module`, driver registry, required address with
   fail-fast, opt-in startup probe (`ping`, off by default), per-instance
   `Destroy`, and the one-concern-one-file
   skeleton (§2.2): `config.go` / `starter.go` / `discovery.go` /
   `client.go` / `observe.go` / `health.go`. Config is one entry per instance:
   the module gates on `gs.OnProperty("spring.<family>")` and binds with
   `conf.BindEach(p, "${spring.<family>}", ...)` because the prefix names the
   implementation. Only a capability-prefixed family shared by several
   implementations declares `backend=<impl>` per entry and binds with
   `conf.BindByBackend[Config](p, "${spring.<family>}", "<impl>")`. There is no
   family-wide default bucket; an entry that needs a value writes it.
   `scripts/check-config-namespace.sh` enforces the `spring.` root at every
   binding site.
   **Returned type a replaceable seam?** → qualify the bean name with the
   implementation (`<impl>.<instance>`, see §2.2); otherwise a second
   implementation's same-named instance registers the same (name, type) key.
   **Dials through discovery?** → build the chain as the same three-piece set every
   time: a `loadbalance.Tracker` attached, `Pool.Pick` paired with `Pool.Complete`
   at the dial site (feeding the dial outcome — without it the tracker is blind),
   and `lbMgr.Chain(resolver, <entry label>)` with the injected
   `*loadbalance.Manager` under the
   *same* `label.ServiceLabel` the entry's executor uses. That is what makes
   `balancer` / `dial-failures` / `request-failures` / `suspend-for` configurable through the
   governance rule instead of hardcoded — no `balancer` key of your own, and no import of
   the policy roots. A client that cannot re-pick (one-shot resolution, or a
   library that owns its own selector) stays out of this on purpose; say so in its
   USAGE.
5. Server? → own port, listen-early/serve-on-ready, graceful `Stop`,
   app-supplied register bean, port-as-startup-gate (no `enabled` toggle — see §2.1).
6. Config-provider? → `conf.RegisterProvider` in `init()` in `starter.go` (no
   `config.go`, one `refresh.Reporter` bean), parse params from the source string,
   cache the client, register the listener unconditionally (not skipped by the
   `optional` early return), call the `gs.RefreshProperties(ctx)` facade from the
   change callback, ship `examples/basic/`.
7. Discovery starter? → define `obsSystem` and report at the seams the initial
   publish and the self-healing path share (`discovery.RegisterAttempt` with
   `ReasonInitial`/`ReasonSelfHeal`, `DeregisterAttempt`, `WeightChange`, and
   `discovery.Synced` on both sync outcomes); never wrap the `Registry`
   interface instead — the self-heal path does not cross it. A discovery-only
   backend of the family (`starter-discovery-k8s`) has no registrar: it defines
   `obsSystem` and reports `discovery.Synced` only, and is registered as an
   exception in `scripts/check-observability.sh` (its discovery section).
   `scripts/check-observability.sh` (its discovery section) enforces this.
8. Add health (`health` switch, on by default) where the component has an
   external dependency to probe, TLS, and destroy where the underlying library
   supports them.
9. Ship a bilingual README pair and an `examples/basic/` with `check.sh` only (no
   deployment scaffolding).
10. Resolve internal deps through `go.work`, never `require`.

## 5. Testing

- **Unit tests own our logic.** Config binding, wiring, command/parameter
  encoding, retry/recover branches — `go test` with substitutes (`httptest`,
  the family's own seams). miniredis is banned: no in-process Redis fake.
- **Real-backend behavior lives in the example.** Atomicity, expiry,
  concurrency, shared state and connection degradation can only be answered by
  the real service. Until a dedicated real-backend behavior/load harness
  exists, every starter with an external dependency proves this layer with a
  self-asserting `examples/basic/` (docker compose or real `REDIS_ADDR`; non-zero exit
  and a success marker). Do not add `//go:build integration` tests; convert
  existing ones — the parts that do not need the real service become ordinary
  unit tests.
- **A starter is not done without one of the two.** Ship unit coverage for
  what we send, and an example smoke for what the backend does.
- **Long-term.** A real-backend behavior/load testing system replaces the
  example smoke for this layer; examples then stay runnable demos.
