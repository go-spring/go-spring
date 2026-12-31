# discovery

[English](README.md) | [中文](README_CN.md)

`discovery` answers one question for infrastructure clients (Redis, MySQL,
MongoDB, Kafka, ...): *"given a logical service name, which live host:port
addresses can I connect to right now?"* A naming service is adapted once;
every client consumes the same contract.

This package is the **read side**, and it is data plane: the resolver and the
in-process endpoint directory are read on the request path by `loadbalance`.
The **write side** — publishing this process (`Instance`, `Registry`, `Server`)
— is a control-plane lifecycle and lives in
[cloud/governance/controlplane/registration](../governance/controlplane/registration/).
Each `starter-discovery-*` backend contributes both adapters.

## Installation

```
go get go-spring.org/cloud
```

## Quick start

```go
import (
    "context"
    "net"

    "go-spring.org/cloud/discovery"
)

// d is the discovery backend bean a starter injected (named after its config
// label, e.g. the "main" backend derived from ${spring.discovery.main}).
// Construct it only when client-side discovery applies — a service name is
// configured and the runtime is not in mesh mode (Runtime.UsesDiscovery).
load, err := discovery.NewResolver(ctx, d, "orders-redis", "")
if err != nil { return err }                    // fail-fast: no endpoints at construction

eps, err := load()                               // the live snapshot, error surfaced
if err != nil { return err }
conn, err := net.Dial("tcp", eps[0].Addr)        // the socket + pool are the client's
```

## Discovery: the backend contract

```go
type Discovery interface {
    Resolve(ctx context.Context, name string) ([]Endpoint, error)
}
```

- `Resolve` returns the current, UNNARROWED snapshot. It may block on the first
  call for a service (seed fetch, bounded by ctx); later calls are cheap reads —
  freshness lives INSIDE the backend, which keeps its cache current however the
  underlying backend notifies it (watch, subscription, poll).
- Narrowing is deliberately NOT a parameter: a backend answers only "which
  addresses exist for this name?", and every consumer's filter means the same
  thing because this package owns the only implementation. `NewResolver` applies
  the fixed scheme and `FilterByMetadata` applies the dynamic selector; a
  caller taking a bare snapshot applies them itself.
- Backends are NAMED BEANS in the IoC container (each discovery starter derives
  one from its `${spring.discovery.<name>}` block named
  "<name>", e.g. "main"); a client
  cites the label in its config and the starter injects the bean by that name.
  The container is the discovery directory — duplicate labels and typos fail
  loudly at wiring time.

No live backend? Use the built-in static backend:

```go
d := discovery.NewStaticDiscovery(
    discovery.Endpoint{Addr: "127.0.0.1:6379", Scheme: "tcp"},
)
```

## Endpoint: eligibility

```go
type Endpoint struct {
    Addr     string            // host:port
    Scheme   string            // "tcp"/"" plain, or "tls", "grpc", ...
    Weight   int               // consumed by loadbalance
    Disabled bool              // operator/provider decree: drain, maintenance
    Healthy  bool              // probe result
    Metadata map[string]string
}
```

`Disabled` and `Healthy` are independent dimensions, and the eligibility order
matters:

```
pick from: !Disabled && Healthy
   none healthy? degrade to: !Disabled
   never: Disabled — not even as a fallback
```

This prevents the classic bug where an operator-disabled instance is
resurrected by the "no healthy → use all" fallback.

## Scheme: the fixed narrowing of a lookup

```go
load, _ := discovery.NewResolver(ctx, d, "orders", "grpc")
eps, _ := load(ctx)
```

The fourth argument is the transport scheme to keep: `""` means "every scheme",
and `"tcp"` / `""` are equivalent (plain TCP). `NewResolver` applies it on every
read with the package's internal scheme filter. It is fixed for the resolver's
lifetime, because narrowing a connection is a construction-time decision, not a
per-read one. It deliberately carries no metadata selector — that is dynamic
selection policy, applied per read by loadbalance/governance:

```go
eps, _ := d.Resolve(ctx, "orders")
eps = discovery.FilterByMetadata(eps, sel)
```

An empty scheme is a no-op — pass config
values through unconditionally.

A selector is a conjunction of typed terms over `Endpoint.Metadata`. The kinds
are a closed set — `exact`, `prefix`, `suffix`, `contains` — and a term is a
pure value, so the same rule can be built in code or decoded from a control
plane. `matcher.Selector.Validate` is the boundary check for decoded rules
(unknown kind, empty key, empty prefix/suffix/contains); validate
once at apply time and keep serving the previous rule on error. There is
deliberately no boolean combinator: "or" belongs one level up, in a list of
rules. An empty selector means "no narrowing", so a control-plane decoder should
reject an explicitly empty selector rather than install "match all".

## Resolver: the bound by-name consumer

```go
backend := discovery.NewStaticDiscovery(/* ... live endpoints from the backend ... */)
load, err := discovery.NewResolver(ctx, backend, "orders-redis", "")
bal, err := loadbalance.New(loadbalance.Selection{Balancer: loadbalance.RoundRobin})
if err != nil { return err }
pool := loadbalance.NewPool(load, bal, loadbalance.NewTracker(loadbalance.TrackerConfig{}), loadbalance.Selection{})
ep, err := pool.Pick(ctx, loadbalance.PickInfo{})
```

- `NewResolver` binds a backend + service name (plus the fixed scheme) once and
  seeds with one synchronous `Resolve` (fail-fast). It has no "not in effect"
  state: callers construct it only when client-side discovery applies
  (`Runtime.UsesDiscovery`), and an entry with no service-name or a mesh-mode
  process takes the client's direct-addressing path instead.
- Each call to the resolver re-reads the backend snapshot and surfaces the
  error — a cheap in-memory read for a cache-backed backend, and honest (a
  backend hiccup is not hidden).
- Endpoint selection — round-robin, weights, consistent hash, failure
  ejection — all of that lives one layer up in
  [`loadbalance`](../governance/dataplane/outbound/loadbalance/README.md), which takes the resolver (via
  the resolver func) as its endpoint source. Discovery itself carries
  no selection policy, and the resolver owns no resources — freshness lives
  inside the backend, so there is nothing to stop.

Prefer to own the endpoint set yourself? Call `Resolve` whenever you need a
fresh snapshot and apply the runtime dimension yourself:

```go
eps, _ := d.Resolve(ctx, "orders")
eps = discovery.FilterByMetadata(eps, sel)
```

The static scheme dimension has no public helper — build a resolver, which fixes
the scheme once, instead of re-implementing it.

## Writing a backend

```go
type myBackend struct{ /* naming client */ }

func (b *myBackend) Resolve(ctx context.Context, name string) ([]discovery.Endpoint, error) {
    // read the cached snapshot (seed it with a backend query on first call,
    // keep it fresh with the backend's own watch/subscribe/poll mechanism);
    // return e.eps — the caller treats the result as READ-ONLY (no assignment,
    // reordering or append, and no Metadata writes), so no defensive copy is
    // needed on this per-request path.
}
```

Narrowing is not the backend's job: it returns the full set for `name`, and the
consumer passes the scheme at construction and applies `FilterByMetadata` per
read.

// in a starter's module wiring:
r.Provide(func() (discovery.Discovery, error) { return &myBackend{}, nil }).Name("default")
```

Concurrency-safe, and SDK-backed adapters (Nacos / Consul / etcd / DNS /
Kubernetes) live in their own starters so this package stays dependency-free.

## Publishing

The publication lifecycle is the control-plane half and lives in
[registration](../governance/controlplane/registration/): `Server` registers this
process into every configured center, deregisters on shutdown (PreStop, the
lossless-drain sequence) and broadcasts weight changes; each backend starter
contributes one `registration.Registry` per configured block. See that
package's README for the `Registry` contract and the lifecycle guarantees.

### Configuration

The discovery configuration surface splits into **three parts**, each
independent and each optionally present on its own:

| part | answers | keys | who sets it |
|------|---------|------|-------------|
| ① instance identity | who am I | `${spring.registration}.*` | providers only |
| ② discovery centers | where to register / discover | `${spring.discovery.<name>.*` (`backend=<impl>`) | providers and/or consumers |
| ③ citation | which center a consumer uses | each client starter's own config | consumers only |

**① Instance identity** — `${spring.registration}.*`: ONE set of fields shared by
every center. `service-name` is the registration intent signal: **set = publish
this process; unset = pure consumer** (registers nothing anywhere).

```properties
spring.registration.service-name=orders
spring.registration.addr=10.0.0.5:8080      # required when registering
# spring.registration.id=                   # optional, derived when empty
# spring.registration.weight=100            # 0 = drained; negative normalized to 1
# spring.registration.version=              # app version, consumers may canary on it
# spring.registration.zone=                 # availability zone, consumers may prefer same-zone
# spring.registration.scheme=               # transport hint (tcp/tls/http/https)
# spring.registration.metadata.zone=cn-north
```

**② Discovery centers** — a capability table, one entry per center:
`spring.discovery.<name>.backend=<impl>` picks the implementation; any number of
entries, any mix of backends (etcd + zookeeper in one process is fine). Each
entry is a bean
named `<name>` serving **both halves**: the write side collected by
`registration.Server` as a `registration.Registry`, and the read side cited by
consumers as a `Discovery` backend. Each backend's full key set lives in its
starter's README/USAGE.

```properties
spring.discovery.main.backend=etcd
spring.discovery.main.endpoints=10.0.0.1:2379
spring.discovery.dr.backend=etcd
spring.discovery.dr.endpoints=10.9.0.1:2379      # dual registration
spring.discovery.bz.backend=zookeeper
spring.discovery.bz.servers=10.1.0.1:2181   # mixed backends
```

**③ Citation** — consumers name a center by its bean name, written in each
client starter's own config; discovery itself needs no configuration, and the
the backend never knows who cites it.

```properties
spring.http-client.users.service-name=users
spring.http-client.users.discovery=main    # bean name "<name>"
spring.http-client.default.discovery=main           # family default
```

How the three relate:

- **① and ② are decoupled**: a block plus `service-name` registers, even if no
  consumer ever cites it; conversely a pure consumer configures blocks with no
  `service-name` and registers nothing.
- **`service-name` set with no block = startup fails** (fail-fast).
- **k8s appears only in ② and ③**: it is a discovery-only backend — citable,
  never registered through (the platform already registers Pods), so it never
  touches ①.
- **One process can be both provider and consumer**: configure ① + ② + ③.

`Server` opens no port; it plugs into the Go-Spring server lifecycle. It ships
no backend of its own — with `service-name` set and no center
configured, startup fails fast ("no discovery center is configured") rather than
registering nowhere.

## The Manager: a directory over backends

`cloud/discovery` also ships a small `Manager`:

```go
func NewManager(backends map[string]Discovery) *Manager
func (m *Manager) Get(label string) (Discovery, bool)
func (m *Manager) Names() []string
```

- **nil-receiver safe** (a nil `Manager` misses on everything, never panics),
  and immutable after construction (lock-free). (2026-10-03)
- It is wired as
  `gs.Provide(func(backends map[string]Discovery) *Manager, gs.IndexArg(0, gs.TagArg("?")))`
  — exactly isomorphic with the resilience / loadbalance / fault authorities
  (whoever owns the type registers it); with no backend beans the map is nil =
  an empty directory.
- The `Manager` is carried by the governance center: `Center` holds a
  `disc *discovery.Manager` field with a `Discovery()` accessor, and
  `NewCenter`'s fifth parameter is that `*discovery.Manager`. **Discovery does
  not enter governance semantics** (the rules document / `adopt` / `dispatch` /
  `Config` schema never touch it) — the center only holds it, never rules on it.
  This single-entry-point decision is deliberate even though it is semantically
  impure; it is not to be reopened. (2026-10-03)
- Clients all resolve through `center.Discovery().Get(label)`: map-injected
  clients (http-client `newRoute`, gateway `newRouteTable`, grpc) hold a
  `*discovery.Manager`; name-injected clients (mongodb / elasticsearch / neo4j /
  redigo / gorm) take a `discoveryLabel string` and do
  `disc, _ := center.Discovery().Get(discoveryLabel)` inside the ctor. The
  parameter name is uniformly `discoveryLabel` (to avoid colliding with the
  governance service `label`).
- Collection injection is still a valid shape for multi-entry clients
  (`map[string]discovery.Discovery` + `TagArg("?")`, the http-client idiom);
  downstream clients have converged on `center.Discovery().Get(label)`.

## Freshness, and why the resolver holds no policy

- `Discovery` keeps only `Resolve` (a snapshot read; the first call seeds it).
  `Watch` / `WatchResult` / the channel contract are deleted, and all freshness
  lives inside each backend — do not propose restoring the `Watch` interface.
  (2026-09-04)
- Freshness mechanism per backend: event push (etcd `clientv3.Watch`, nacos
  `Subscribe` callback refreshing a cache), read-through TTL (the DNS type, no
  goroutine), informer (k8s endpointslice, `Close` stops them all), or a
  blocking-query loop (consul).
- `discovery.Resolver` is the function type `func(ctx context.Context) ([]Endpoint, error)`; the
  constructor `NewResolver(ctx, backend, name, scheme)` binds backend+name once,
  seeds with a synchronous `Resolve` (fail-fast), and holds **no resources and
  no `Stop`**. Callers construct it only when client-side discovery applies
  (`Runtime.UsesDiscovery`); mesh and missing service names never reach it.
- **The resolver does no endpoint selection.** `Pick` and the internal mini-RR
  are deleted; selection belongs entirely to `loadbalance.Pool`. The resolver
  (connect time, slow) and the pool (per request, fast) are two selectors for two
  timescales — connection-pool clients use the former, RPC/http-client use the latter.
  A future infra client that needs weighted reconnects should layer
  `loadbalance` internally; **do not add a policy to the resolver**. (2026-09-04)
- `Pool` takes a `discovery.Resolver` directly:
  `NewPool(resolver discovery.Resolver, bal Balancer, tracker *Tracker, sel Selection)`, and
  `Pool.Pick` propagates the source error. `EndpointSource` / `SourceFunc` are
  deleted; `discovery.Allows` long ago moved to loadbalance's private
  `admission`.
- Connection-pool consumption shape: `NewPool(resolver, bal, NewTracker(TrackerConfig{}), Selection{})`, then
  `pool.Pick(ctx, PickInfo{})` inside the dial closure; gormcore offers the shared
  `Common.NewResolver` / `NewPickPool`.
- "Cloud has no spring dependency" was downgraded from an iron rule to a
  default preference (the user may explicitly break it).

## Backend starter conventions

- A discovery backend is a **named bean** in the container — the bean name is
  the config label verbatim, no prefix — not a global map inside
  `cloud/discovery`. `RegisterDiscovery` / `GetDiscovery` are deleted.
  (2026-09-08)
- `NewResolver(ctx, d Discovery, name, scheme string)` takes the injected
  instance; the caller has already decided in-process discovery applies, so `d`
  and `name` are preconditions (the entry takes its direct path otherwise).
- Copy `starter-discovery-etcd` when writing a new backend (files
  `discovery.go` + `registry.go`): `r.Provide().Name()` + a bean `Destroy`; a
  label that is configured but injects nil must **fail loud**, listing the
  available names.
- Non-exported backend implementation type names (`etcdRegistry` /
  `zkRegistry` / `consulRegistry` / `nacosRegistry`) need not mirror the
  interface name (precedent: `staticBackend implements Discovery`).
- `Registry.UpdateWeight(ctx, inst, weight)` signature trap: in the etcd
  implementation `inst` is used only for locating; its other fields — including
  `inst.Weight` — are ignored. Do not take the current behavior as the contract.

## Registry family configuration (v2 — the old single-block scheme is dead)

- The namespace is **`spring.discovery.*`**, a capability table shaped like
  `spring.lock` / `spring.gorm`: one entry per center,
  `spring.discovery.<name>.backend=<impl>`, each backend starter claiming its
  own entries with `conf.BindByBackend`. There is **no default block**.
  The instance identity is NOT in this table — it lives under
  **`spring.registration.*`** (`service-name`, `addr`, `weight`, ...), because
  every direct child of `spring.discovery` is read as a center entry. (changed
  2026-12-09; before that the table was `spring.discovery.<impl>.<name>` and
  the identity sat beside it, with no `backend` field.)
- One entry, one backend bean named `<name>`, the **same bean
  implementing both `registration.Registry` and `discovery.Discovery`** (one bean,
  two Exports); connection / liveness / key-prefix or namespace have a single
  source.
- `discoveryServer` is the one `gs.Server`, injecting
  `Registries []registration.Registry  autowire:"?"` to collect **every** registrar
  across backends: register all when ready / deregister all on PreStop /
  broadcast `UpdateWeight`; it binds the `${spring.registration}` identity
  (`service-name` being the registration-intent signal). Backend starters
  `import _` transitively; Go package-init dedup guarantees a single `Server` —
  do **not** use `OnMissingBean` to negotiate.
- A client cites a center with `discovery=main`: the key is `discovery`,
  the value is the backend bean name — the bare instance name, with no backend
  prefix (one name is one entry, so names cannot collide across backends).
  Client side each entry names its own backend:
  `spring.redis.<name>.discovery=main`.
- Server side defaults to writing everywhere: several blocks + a `service-name`
  = Dubbo-style full dual registration; a pure consumer = blocks with no
  `service-name`.
- The backend is a VALUE of the entry (`backend=<impl>`), selected by
  `BindByBackend`; no global type registry or activation negotiation — each
  starter scans the table and binds only its own entries, and the container
  only assembles.
- Registration shape: each backend builds one shared client bean (with a
  startup probe); both the registrar `Server` and the discovery-side backend
  derive from it; the discovery-side bean is derived from the center
  automatically (default name = backend name), so a dual-role app configures the
  cluster once and reads and writes under the same prefix/scope without drift.
- New backends copy the four existing shapes (`BindByBackend(p, "${spring.discovery}", "<impl>")`
  + `OnProperty` prefix + double Export + import the core); registrars need no
  name (interface collection); multiple clusters = multiple blocks.
- `k8s` is in the backend family — config `spring.discovery.<name>` with
  `backend=k8s`, bean `<name>`, client `discovery: <name>` — but the **directory name stays
  `starter-discovery-k8s`** (it was not renamed to `starter-registry-*`). Naming
  uniformity beats the "registry implies a write side" argument: backends with no
  registrar are still in the family, documented as discovery-only.
- **Discovery-only member marker:** it does not import the registry core, offers
  no `registration.Registry`, and reads neither `${spring.registration.service-name}`
  nor `.addr`. That exception is registered in three places (don't flag it as a
  misconfiguration): `scripts/check-observability.sh`'s `NO_REGISTRAR="k8s"` and
  `starter/DESIGN{,_CN}.md` §3/§4. A discovery-only backend still reports the
  read side (`obsSystem` + both success and failure `discovery.Synced`).
- etcd and zookeeper each hold a verbatim-duplicate `instanceValue` JSON struct
  (and `withDimensions`) and are **not merged**: the wire format is each
  backend's frozen compatibility surface; sharing the type would couple the two
  formats' evolution (a field added for one would silently become another's
  stored data). The three "similar-looking" layers — `config` (binding),
  `registration.Instance` (domain), `instanceValue` (storage) — serve different
  roles; don't propose sinking them down.
