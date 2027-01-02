# Go-Spring Architecture & Boundaries

[English](ARCHITECTURE.md) | [中文](ARCHITECTURE_CN.md)

This is the **authoritative map** of what lives in each top-level directory, what
must *not* live there, and how new code is routed to the right place. Its job is
to keep the repository from drifting: when in doubt about *where* something
belongs or *whether* it belongs at all, this document decides.

It is a map, not an encyclopedia. Per-module design rules live in their own
`DESIGN.md` files; this document links to them rather than repeating them (see
[AGENTS.md](AGENTS.md), "Maintaining Conventions": link, don't repeat).

## 1. The Layered Model

The repo has **no `go.mod` at the root**. Every subproject owns its own module
and dependency graph. Modules are organized into layers, and **dependencies flow
one way only — never in reverse**:

```
  foundation        core          ecosystem        integration       tooling
 ┌──────────┐   ┌──────────┐   ┌──────────┐   ┌──────────────┐   ┌─────────┐
 │ stdlib/  │──▶│          │──▶│  cloud/  │──▶│   starter/   │   │   gs/   │
 │ log/     │   │ spring/  │   │          │   │  starter-*   │   │  gs-*   │
 └──────────┘   └──────────┘   └──────────┘   └──────────────┘   └─────────┘
       │              │                │                │
       └──────────────┴────────────────┴────────────────┘
                            ▲
              consumed by demos & template (never depended on in reverse)
        contrib/   layout/            (+ website/ docs/ scripts/ skills/)
```

Verified dependency facts (do not violate):

- `stdlib/` has **zero third-party dependencies** — standard library only. It is a
  general-purpose utility library (a completion of the Go standard library:
  types, encoding, collections, ...); beyond utilities it also hosts **pure
  semantic pieces with no ecosystem dependency** (`httpsvr`, `httpclt`).
  The conditions a new subpackage must meet, and how a utility package is named
  after the standard-library package it wraps (`timeutil` for `time`), are stated
  only in [stdlib/README.md](stdlib/README.md).
- `log/` depends on `stdlib/` (plus an ANTLR parser for its config grammar); it is
  a foundation module, not part of `spring`.
- `spring/` depends on `log/` and `stdlib/` only, and contains **only the pure
  core**: `gs` (IoC container, lifecycle) and `conf` (layered configuration
  engine). The only other thing in it is a very small `starter` package, which lets
  a starter declare its component name, config family and `Config` in one call to
  `starter.Component` from its own `init()`. No third-party business package, no
  capability families.
- `cloud/` (module `go-spring.org/cloud`) is the **ecosystem abstraction library**:
  the governance runtime `cloud/governance` (the control plane, the data plane and
  the composition roots), plus capability families such as cache, discovery, lock,
  messaging, scheduling, actuator, security and traffic. The capability abstractions
  do not require a container, but a package that owns a default bean registers it
  through `gs` in its own `starter.go`, as `cloud/cache`, `cloud/discovery`,
  `cloud/lock`, `cloud/scheduling` and `cloud/experimental/batch` do.
  `cloud/scheduling` and `cloud/experimental/batch` also fold in their single
  `Server` / runner, while interchangeable backends (such as `starter-lock-*` and
  `starter-batch-redis`) keep their gs wiring in the starter. So it depends on
  `stdlib`, `log` and `spring`, but **never on a `starter`**. The plane layout inside
  the governance runtime is in
  [cloud/governance/README.md](cloud/governance/README.md).
- `starter-*` and `gs-*` sit on top and may pull third-party packages.
- Nothing in a lower layer may import a higher layer. A `starter` importing
  another `starter`, or `spring`/`cloud` importing a `starter`, is a layering
  violation. The rule of thumb: **abstractions go in `cloud`, third-party SDKs
  and gs wiring go in a starter, pure semantics go in `stdlib`**.

**Internal deps resolve through `go.work`, never `require`.** Adding a `require`
on an in-workspace module sends `go mod tidy` to the proxy and 404s. See the
[go.work](go.work) `use` list for the full module set.

## 2. Directory Responsibility Matrix

| Directory | Layer | Purpose (one line) | Belongs here | Does **not** belong here | Deep dive |
|---|---|---|---|---|---|
| `stdlib/` | foundation | Zero-dependency general-purpose utilities (a completion of the Go standard library) | Pure Go helpers — types, encoding, collections, hashing, text, ... | Any third-party import; capability abstractions / driver registries (those live in `cloud/`); container/DI logic | [stdlib/README.md](stdlib/README.md) |
| `log/` | foundation | Structured logging model, config grammar, adapters | The logging model, appenders, field encoding, log config parser | Business logging; hard deps on `spring` | [log/README.md](log/README.md) |
| `spring/` | core | IoC container, dependency injection, app lifecycle, layered config engine — the pure core (`gs` + `conf`) | Bean model, injection, start/stop state machine, config binding/refresh | Third-party business packages; capability abstractions (those live in `cloud/`); integration code that wires a real backend | [spring/README.md](spring/README.md) |
| `cloud/` | ecosystem | Capability abstractions: governance, discovery, cache, lock, messaging, scheduling, ... | Ecosystem interfaces + driver seams usable with or without the container; the default wiring that a package owning a default bean ships in its own `starter.go` | Spring imports beyond those; third-party SDKs; gs wiring for a pluggable backend (that belongs in its starter) | [cloud/](cloud/) per-family docs |
| `starter/` | integration | One module per third-party service/framework, wired into the IoC container | `starter-*` modules following the five archetypes; the family design guide; one single-process example per capability under `starter/<family>/examples/` | Business logic; deployment scaffolding; a *new* shared-helper package living only to serve starters (use an existing natural home instead - see trap below) | [starter/DESIGN.md](starter/DESIGN.md) |
| `gs/` | tooling | Dev tools: scaffolding (`gs`), the governance-rule workbench (`gs-console`), schema checks (`gs-schema`), code generation (`gs-http-gen`), mocking (`gs-mock`) | CLI/codegen/tooling that operates *on* projects; the `gs/experimental/` area | Runtime framework code; anything imported by a running app | [gs/README.md](gs/README.md) |
| `contrib/` | demo | Runnable examples a starter example cannot show | Two-process e2e probes and the cross-starter contract tests (`conformance/`) | Anything a starter example can show (that lives under `starter/<family>/examples/`); reusable modules (those become `starter-*`); deployment scaffolding | [contrib/DIRECTORY_CONVENTIONS.md](contrib/DIRECTORY_CONVENTIONS.md) §0 |
| `layout/` | template | The project skeleton `gs init` stamps out | Template files, agent rules, per-protocol IDL layout | Framework implementation; anything not meant to be copied into a user project | [layout/DESIGN.en.md](layout/DESIGN.en.md) |
| `website/` | site | Documentation site **source** (Node.js) | Markdown content, site config, assets | Build output (that is `docs/`) | — |
| `docs/` | site | **Published** site output (GitHub Pages; has `CNAME`) | Generated HTML/assets | Hand-authored source (edit `website/` instead) | — |
| `scripts/` | ops | Repo-maintenance scripts | Module checks, release, history audit | App runtime code; per-project build scripts | — |
| `skills/` | agent | Agent skills shipped with the repo (e.g. `gs`) | Skill definitions | Runtime framework code | — |

## 3. Where Does New Code Go? (decision guide)

Answer top-down; the first match wins.

1. **Is it a runnable demo or reference app, not meant to be imported?**
   - Demonstrates a starter → `starter/<family>/examples/<feature>/`.
   - What a starter example cannot show (a two-process e2e, the cross-starter
     contract tests) → `contrib/`.
2. **Does it integrate a specific third-party service/framework** (Redis, GORM,
   Kafka, a web/RPC framework, a config center, ...)?
   → a `starter-*` module under `starter/`. Pick the archetype from
   [starter/DESIGN.md §2](starter/DESIGN.md) — it fixes lifecycle, port, and
   config-prefix behavior.
3. **Is it a dev-time tool** (scaffolding, codegen, mocking, GUI) that operates
   *on* projects rather than running inside them? → `gs/gs-*`.
4. **Is it container / DI / lifecycle / config logic?** → `spring/` (a
   subpackage of `gs`/`conf`). **Is it a capability abstraction** (interface +
   driver seam, e.g. cache, governance, discovery) with no third-party business
   dependency? → `cloud/`. If it needs a third-party import, the abstraction
   stays in `cloud` but the concrete backend — and the gs wiring — belong in a
   `starter`.
5. **Is it a reusable general-purpose utility** (types, encoding, collections,
   ...) with **zero third-party dependencies** and no framework/capability
   concern? → `stdlib/` (or `log/` if it is logging).
6. **Is it documentation?** Author in `website/`; never hand-edit `docs/`.

Two recurring traps:

- *"I'll just add a small helper shared by two starters."* No — cross-starter
  shared helper packages are disallowed when no natural home exists
  ([starter/DESIGN.md §3](starter/DESIGN.md)). First check whether one of the
  existing natural homes covers it - `cloud/security` (TLS config),
  `cloud/actuator/health.Indicator` (the health indicator),
  `stdlib/errutil.RequireField`/`RequireAny` (fail-fast validation). If yes,
  import it. If no, inline per-starter; a shared package materializes only
  when its nature points at a real home, not when two starters happen to
  share a snippet.
- *"This abstraction needs a Redis client, I'll put it in stdlib."* No — two
  things are wrong. It is not a pure utility (it is a capability abstraction, so
  its home is `cloud/`, not `stdlib/`), and the moment a third-party import is
  required it cannot live in either foundation layer. The pattern is:
  **abstraction + driver seam in `cloud/`, concrete backend in a `starter`**
  (see `cloud/cache`, `cloud/lock`, `cloud/discovery`).

## 4. Scope Red Lines (non-goals)

These are deliberate limits. Expanding past them is drift, not progress.

- **`stdlib/` stays dependency-free.** The value of the foundation layer is that
  any module can use it without inheriting a dependency graph. A single
  third-party import defeats the purpose.
- **`spring/` is not a web framework.** The built-in HTTP server intentionally
  does **not** provide a framework-level context object, parameter binding /
  response auto-serialization, route grouping or priority, or template rendering.
  Those belong in a web-framework `starter` (gin/echo/hertz/...). See
  [OUTLINE.md](OUTLINE.md) §五 "内置 HTTP Server".
- **`starter-*` is integration only.** A starter wires *one* third-party
  service/framework into the container and lifecycle — no business logic, no
  deployment scaffolding, no cross-starter abstractions.
- **`contrib/` is a demo, not a product.** It exists for smoke
  testing and integration demonstration. Do not add deployment scaffolding
  (`build.sh`, `bootstrap.sh`, extra `script/` dirs); keep to the source plus the
  standard scripts that [contrib/DIRECTORY_CONVENTIONS.md](contrib/DIRECTORY_CONVENTIONS.md)
  lists.
- **Prefer framework-native mechanisms; unify only where none exists.** Do not
  layer a Go-Spring abstraction over a capability each framework already ships
  (e.g. RPC provider registration). The reasoning and the current
  have-native-vs-candidate breakdown are in
  [starter/DESIGN.md §3](starter/DESIGN.md).

### 4.1 Closed proposals (do not re-propose)

This section records **proposals that are closed**. An entry here means that no
code is added for it, that a deleted component is not revived, and that it is not
treated as a gap again. If the environment or the requirement really changes later,
then update this section first before starting work.

#### Explicitly not built (product / capability)
- An in-process event bus: not built; bean order relies on `DependsOn`.
- A distributed ID: not built; the business picks snowflake or leaf itself.
- WebSocket gets no go-spring capability layer (2026-12-08). There are two reasons.
  First, the neutral `Conn` was lossy, with no ping/pong, no close code and no read
  limit. Second, nothing had grown on top of it, no governance and no server. When
  an application needs it, then an upgrader built from config is a few lines of
  `gs.Provide`, and the application uses the library directly. The framework-owned
  transports, `starter-goframe/ws` and `starter-kratos/ws`, stay.
- A parameter-validation capability layer (`cloud/validation` / validator): not
  built; it belongs to http-gen at generation time.
- Delayed messages and a unified transactional-message abstraction: not built; point
  to each MQ starter's native capability.
- Rate limiting does not select rules by metadata; metadata can only be a
  bucket-key dimension.
- An inbound server `Config` gets no `shutdown-timeout`; draining relies on the
  per-request timeout plus the grace period on the deployment side.
- Outbound concurrency limits and full-probe probing: see F-6 / F-8 in `STATUS.md` (deferred; do
  not treat them as a gap again).
- gs-schema `-docs` validation, deduplication of Redis scripts through EVALSHA, and
  validation of unclaimed gorm backends: deferred.
- Service governance does not connect to `gs_dync` / `RefreshProperties`; dynamic
  values go through capability/source only.
- `@Cacheable` annotation caching with an L1/L2 multi-level cache, and region/zone
  multi-level affinity (2026-08-27).
- Also not built for ecosystem reasons: database and table sharding, a generalized
  Cloud Bus, batch skip/flow, cluster rate limiting and hot-parameter limiting,
  actuator's `/shutdown` and `/mappings`, a canary-release platform, persistent
  scheduling with misfire handling, and an HTTP-pull config source. The filter is to
  skip what the ecosystem has left behind, to skip what another ecosystem already
  does, and to build only what concerns the Go ecosystem.
- Items the cloud audit verdicted **"leave as-is"**: the four fields of
  `health.Indicator` (`Name`, `Probe`, `Groups`, `Optional`), the directory ownership
  of podinfo, the customizable key of `traffic.Propagator`, resilience's dual registry
  not merging types, and contract's pure-HTTP shape (2026-08-26).

#### Deleted components (do not revive)
- `starter-go-redis` and every go-redis dependency: deleted; only redigo is kept.
- The Kafka sarama version: deleted; only franz-go is kept, split into a producer
  and a consumer starter.
- `starter-memcached`: deleted; reviving it needs a Dapr-style state-store
  abstraction first.
- `cloud/websocket` and the gorilla and coder starters: deleted.
- The old outbound `PoolObserver` and the connpool event seam (unrelated to the
  current `outbound.Runtime.PoolObserver` / `connpool.Observer` metric seam), and
  the server-side `resilience` Driver: deleted, not revived.
- The `serving` global signal of `actuator/endpoint`, that is `MarkServing()` and
  `IsServing()`, was deleted wholesale (2026-10-03). An `*endpoint.Endpoint` bean that
  nobody collects is simply not assembled and stays silent. Do not add the signal
  back under a "startup detection" name.
- dubbo's former outbound timeout and retries bridge, its `fault` filters and its
  consumer wrapper were deleted together with the client side on 2026-12-08. Do not
  restore them.

#### Kept unchanged (decided; do not propose deleting them, 2026-09-08)
- `starter-gateway`'s `RegisterFilter(name, FilterFactory)`, and `starter-otel`'s
  `RegisterSpanExporter`, `RegisterMeterExporter` and `RegisterPropagator`.
- `cache.Codec`, which is a deliberate user extension point, and each client
  starter's Driver interface, which is the multi-implementation convention.

#### Family boundaries (do not propose merging or restoring them)
- RPC servers: kitex and go-zero are single-instance, dubbo has many Servers on one
  Instance, goframe, grpc and thrift are multi-instance, and trpc is the
  process-level special case. There is no server-only library, and `ServiceRegister`
  has been deleted.
- discovery, lock, gorm and session use the capability table
  `spring.<capability>.<name>.backend=...`; the other `BindEach` families do not
  follow.
- lock has no `instances` or `default` level, and gorm's `backend` does not go into
  Config.

## 5. Extensibility Is the Framework's Contract

Go-Spring exists to serve every team's full range of scenarios; it cannot ship a
fixed feature set and hope it fits. So in the framework layers — `stdlib/`,
`spring/`, `cloud/`, `starter/` — **extension points are not optional**:

- **Every capability leaves a seam.** A capability abstraction defines the
  interface + driver registry; concrete behavior plugs in behind it. A scenario
  the framework didn't anticipate must still have a way in — otherwise the
  architecture fails by omission, not by a visible bug.
- **Built-ins ride the same seams they expose.** Go-Spring's own built-in
  implementations must go through the very extension points offered to users,
  never a privileged private path — `cloud/cache`'s Memory backend,
  `cloud/governance/dataplane/outbound/resilience`'s built-in strategies, and the starter archetypes all
  consume their own registries/interfaces. If a built-in can't be expressed
  through the public seam, the seam is wrong, not the built-in.
- **A capability package ships the fake for its own seam.** An interface's
  author owes its consumers an in-package stand-in — `cache.Memory`,
  `lock.MemoryLocker`, `discovery.NewStaticDiscovery`, `messaging.Recorder` —
  otherwise every consumer hand-rolls one in its own test file (the rule behind
  `testing/fstest` and client-go's `fake`). A stand-in earns its place only
  under three conditions: it implements a *public* seam application code
  depends on (not an internal utility such as `connpool.Pool`, nor a
  starter-author seam such as `redis.Terminal`); it claims only the semantics
  it can honor — a recorder records, it does not deliver; a map is not a Redis
  server, so backend semantics (TTL, atomicity, redelivery, connection
  degradation) stay out of fakes and belong to the example smoke suite; and the
  framework's own tests consume it, so the fake is verified code rather than
  dead weight.
- **An extension is a layer, not a table entry.** Prefer the onion: wrap the
  thing you extend (`Manager.WrapClientExecutor(inner)`, `Observe(inner Driver, ...)`,
  a middleware chain) instead of registering a name in a global map, and instead
  of every call site writing into one package-level state object. Layers compose
  by nesting — retry → circuit breaker → bulkhead → observe — each knowing only
  the interface it wraps and owning the state it accumulates (its lifetime is
  the wrapped object's; see §6.12). A
  registry keeps its place as the *selection* mechanism (a config value picks an
  implementation), but what it hands back has to be a layer carrying the behavior
  and the state, not a global that the behavior writes into. The client-side
  embodiment of this rule is the hollowed client chain — a client whose library
  delivers a concrete, hook-less type embeds an `Inner*` interface (identity
  layer over governance layer over raw adapter) instead of holding the raw
  instance privately; see [starter/DESIGN.md §2.2](starter/DESIGN.md).
- **A layer only sees what crosses the seam it wraps, so wrap the lowest thing
  every path crosses.** If a path bypasses the interface — a library's internal
  retry, a self-healing re-registration that never re-enters `Register` — a layer
  around that interface silently misses it, and silent missing coverage is worse
  than having no layer at all. Wrap the primitive both paths funnel through, or
  read the bypass as evidence that the seam sits in the wrong place — the same
  verdict as "if a built-in can't be expressed through the public seam, the seam
  is wrong, not the built-in".
- **This is a framework-layer duty, not a universal one.** Downstream business
  code (apps stamped from `layout/`, and `contrib/`) follows YAGNI
  instead: leave a seam only when a real second case crosses the line (see
  [CODING_GUIDELINES.md §1.1](CODING_GUIDELINES.md)). The framework's line
  is crossed almost by definition; a business app's rarely is.
- **Aggregator starters are the consumers that keep this honest.** A company
  baseline starter (`starter-luohua`, DESIGN §2.5) re-bases a whole fleet onto one
  organization's conventions by composing other starters *through these same
  seams* — it is the first external consumer of every seam, so a seam that only
  its own built-in can use is caught the moment an aggregator needs it.

The concrete extension-point shapes (driver registry, seam interface,
Provider/Contributor, functional hook) and the "abstraction in `cloud`, backend
in `starter`" rule are catalogued in §2–§3 above and in
[starter/DESIGN.md §2](starter/DESIGN.md).

## 6. Design Principles

The rules below decide *what the framework is allowed to do*, independent of any
single module. Per-module mechanism detail lives in that module's doc; this
section holds the cross-cutting verdicts and the decisions already made.

### 6.1 The container only assembles

The IoC container assembles; it does not adjudicate. To evaluate an extension
point, ask: does it solve a real problem for the *user*, or a problem an earlier
design decision created? A three-level cache to break circular dependencies
solves a self-inflicted problem (injection by type) — not legitimate. A family
collection point answers a real need — legitimate.

- **No `@Primary` / priority markers.** Multiple candidates are expressed with
  "inject by name wins" plus a condition (`OnMissingBean` / `OnSingleBean` /
  `OnProperty`), which decides *whether a bean exists*, not *which of several
  wins*. Do not propose a container-level `@Primary` or "auto-pick one when
  several beans match a type" — the answer is: name the injection point, or add
  a condition.
- **A condition is judged before anything is bound, and it compares text.**
  A `Condition` is evaluated while modules and beans are still being resolved,
  so it can ask whether a property or a bean exists and it can read a
  property's text, and it cannot read a bound `Config` struct. A check that
  needs the struct goes in a field `expr` or in `Validate()`, which run while
  the struct is bound. `HavingValue` compares the property's text with the
  given string exactly, and only a value that starts with `expr:` is evaluated
  as an expression, so `HavingValue("true")` does not match `True`.
- **A constructor's unfilled parameters are injected by type.** When a
  constructor is registered with fewer arguments than it has parameters, the
  container fills each remaining parameter by type, as `TagArg("")` would. The
  hertz server starter relies on this: `newServer` is registered with four
  arguments and takes `*inbound.Runtime` as a fifth, which the container
  injects.
- **Rejected outright, on the same ground:** runtime scanning, compile-time DI,
  and implicit interface indexing. These are instances of "assemble, don't
  adjudicate".
- **No `autoconfig.exclude`.** Starters register under a configuration-key
  condition and are off by default (no config = no assembly). There is no
  exclude / blacklist / disable-list mechanism; a new starter must gate
  registration on a config key, `init()` must never `Provide` unconditionally
  (`starter.Component` only declares metadata and registers no bean, so it does not
  count),
  and a component that should be on by default needs explicit user sign-off plus
  an explicit `enabled` switch (the pprof precedent). The one thing a starter
  may register unconditionally is a default implementation that a config key
  selects (the Driver rule below): it is inert until an entry's key resolves
  to it.
- **A default bean is either gated on a condition or selected by a config key.**
  When nothing in the config selects the implementation (an observer, a store),
  the default steps aside via `OnMissingBean` and is gated by `OnProperty`.
  When a key already names the implementation, the module registers its default
  unconditionally and the key decides — the Driver rule (since 2026-12-10,
  outbound clients): every client starter registers its bundled `DefaultDriver`,
  an empty `${driver}` key means the single Driver bean in the container, and
  once the application contributes its own an empty key is an ambiguity error
  naming the candidates. Inbound servers register no default at all: each
  entry is built by the `Server` bean named after it, and an entry without one
  fails construction (`starter/DESIGN.md` §2.1). Nothing is displaced
  implicitly; the application names the bean to use.
- **A selection key resolves from properties alone, and a family-wide default
  is a property.** An entry's selection key (`${driver}`, …) is a pure function
  of the entry's properties and the compiled-in defaults, never of what the
  container happens to hold: one candidate is the default, and two are an
  error. The key is made required only when omission is itself likely a mistake
  (no bundled implementation to default to), and then zero candidates fail too.
  Do not turn this into "every entry must set the key" — a pasted value is not
  a decision, and the conflict error is what forces the re-decision when a
  second implementation arrives. When every entry would otherwise name the same
  value, add a family-level selection key (`spring.<family>.default-driver`)
  instead of making the key mandatory, and instead of letting a bean's presence
  change the default (`OnMissingBean`-style). The key is for selection only,
  never a bucket of shared values. The mechanics are in `starter/DESIGN.md`
  §2.2 (2026-12-16).
- **DI is an ecosystem-layer decision, not a component one (2026-12-31).** A
  single component or library — a `cloud` capability, a `stdlib` helper, any
  reusable piece — is designed without dependency injection: it takes its
  collaborators through explicit constructor parameters, fields or setters, and
  can be built, run and tested without the container. Which bean fills a
  collaborator, which default bean steps aside, and which lifecycle contract a
  component joins are decisions of the ecosystem layer, made in the starters
  and in the `starter.go` of a package that owns a default bean. Both layers may
  live in one package, but the component files do not carry bean registration
  and do not assume their collaborators arrive by injection. Consequences: a
  component used both standalone and inside the container defaults to
  go-spring's implementation in its standalone constructor or fallback and
  exposes a field or setter so the container can pass the process bean; whether
  a dependency can be nil is decided by production assembly, so the component
  adds no nil check for a value the assembly always supplies (see the guard
  order in `CODING_GUIDELINES.md` §4). Why: a library that assumes DI can only
  be used inside the container, and a component that builds its own default
  instead of taking the process bean silently drifts from the application's
  convention.

### 6.2 The onion, applied

§5 states the onion as the framework's extensibility contract. The families that
embody it: `cloud/lock.ObservedLocker`, `observe.WrapClientExecutor` on both the
inbound and the outbound side of the governance runtime, and
`WrapExec` and `WrapTransport` on `TransportConfig` in `starter-http/client`.

- An `*endpoint.Endpoint` bean that nobody collects is simply not assembled and
  stays silent. Adding a global serving signal for it is a closed proposal, recorded
  in §4.1.

### 6.3 Method-level cross-cutting concerns

Method-level concerns that wrap a business method (transactions, security) do
**not** get a shared interceptor-protocol package. Each family carries its own
minimal decorator shape, composed by ordinary function nesting (the middleware
pattern) — `cloud/experimental/aspect` was deleted for this reason.

- **The governance runtime is laid out by plane.** Under `cloud/governance/`,
  `controlplane/` holds the control plane, `dataplane/` holds the two direction
  trees (outbound and inbound), and `capability/` holds the neutral mechanisms that
  both planes consume and neither owns; the ownership criterion is in §6.12.
  Dependencies only point down: the control plane may import the data plane and the
  capability tier, the data plane may import the capability tier, and never the
  reverse. A data-plane package importing the control-plane root package is the one
  way this layering can create an import cycle. Packages with consumers outside the
  planes (`discovery`, `traffic`, `observability/attrs`, `observability/conf`) rise
  to the top level of `cloud/`. Two couplings are kept on purpose: the control-plane
  document embeds the data-plane policy types it is responsible for, and the two
  vocabularies `registration.Instance` and `discovery.Endpoint` are kept in sync by
  the backend starters. Details are in
  [cloud/governance/README.md](cloud/governance/README.md).
- **Client and server are two separate authorities, and they no longer share a
  shape.** Outbound goes through `chain.Executor`, which is one around-function, N
  retries, an `Operation` declaration and a `Recorder` write-back. Inbound goes
  through `cloud/governance/dataplane/inbound/admission`, which is a `Guard` bound to
  one server instance: one judgment (`Admit`) and one completion (`Done`), no retry,
  and no `chain` types. An adapter gets one Guard per server instance from
  `admission.Manager.GuardFor`. `outbound.Runtime` and `inbound.Runtime` each hold
  the data-plane objects of one direction and are deliberately not merged.
  `starter-luohua` contributes outbound behavior only, while
  `starter-governance-sentinel` contributes a rate-limit algorithm
  (`ratelimit.Provider`) that is not bound to a direction. A new manager
  elsewhere that merges inbound and outbound is a regression.
- **A service label is a governance convention, not a private helper of each
  starter.** Both directions and every protocol adapter must build it with
  `cloud/governance/capability/label.ServiceLabel`. A starter must never implement
  the join itself, because a client rule and inbound admission match on the same
  string.
- Do not propose any "unified interceptor chain / AOP protocol" package,
  including for future method-level governance / idempotency / method-level
  locks — when such a case appears, that family carries its own decorator.
- New method-level cross-cutting code copies the shape and documentation wording
  of `GlobalTransactional` (whose doc states explicitly "deliberately no shared
  interceptor-chain protocol").

### 6.4 Ecosystem mainline: batteries included + specializable

go-spring is a complete, batteries-included ecosystem (usable standalone with no
company extension) *and* is designed to be specialized wholesale into a
company's own ecosystem through extension — without forking, and without
hard-coding any one company's defaults. Everything is designed and implemented
around this principle (2026-09-06).

- The invariant that holds at every layer (recursively across framework →
  company umbrella → app): everyone has a default; every default enters through
  a public seam; every default can be explicitly overridden by a higher layer
  (through the two mechanisms of §6.1: a key that names the implementation, or
  `OnMissingBean` plus an `OnProperty` gate). Contracts live in the
  neutral layer; defaults live in the replaceable layer.
- In one line: there may be many layers, but each layer does exactly one thing —
  provide a default and leave a seam.
- Every default / every seam is annotated with "which is the standard component
  + where the company's customization slot is" (three states: framework-owned /
  company-mandatory / config-declared).
- Coexistence transition: any capability that crosses a process boundary and has
  an existing company convention must be able to "read the old on the way in and
  write the old on the way out", with business code reading only the neutral
  in-process contract, unchanged.
- Abstraction criterion (all three required): the capability (a) has an existing
  company convention ∧ (b) will coexist old-and-new ∧ (c) has a real neutral
  contract — otherwise it is premature abstraction (this is why the repo rejects
  `aspect` and a shared interceptor).
- Gold-standard shape: a neutral contract (what business reads) + a
  wholesale-replaceable implementation (registry / `OnMissingBean` /
  config-selected); the boundary does only old↔new translation.
- Every default / extension must carry actual, observable, verifiable behavior;
  a pure alias / empty shell is inert, so problems go undiscovered.

### 6.5 Wrap mature components

Prefer wrapping a mature component over building your own. Maintain an
abstraction layer only where a domain has multiple interchangeable components
(2026-09-01).

- An abstraction layer is justified only by at least two interchangeable
  implementations (or a clear multi-backend roadmap); with a single backend,
  wrap that component directly.
- "go-spring builds its own X" needs an argument that no mature component exists
  in that domain; a mature component's long-tested edges (dialects, concurrency,
  locking) mean rebuilding pays the tuition again.
- Cloud-native trade-off: gRPC / thrift protocol work need not be complete —
  lean on mature frameworks (dubbo-go, kitex, ...) that ship a full RPC
  ecosystem (2026-08-11). Registry backends are the five `starter-discovery-*`
  (consul, etcd, k8s, nacos, zookeeper); outbound addressing prefers `name` over
  `addr` when both are set, and no further static discovery backend is added.
  The rules live in `cloud/discovery` and [starter/DESIGN.md §3](starter/DESIGN.md).
- **Do not connect go-spring governance to components that ship their own
  governance ecosystem** (2026-09-12). Criterion: does the component ship its
  own governance / observability ecosystem (connecting would duplicate or fight
  it)? Check whether its starter exposes the framework's own
  observer / registry / middleware / filter config blocks.
  - **Every web / RPC framework server uses the `Server` bean seam since
    2026-12-19** (gin, echo, hertz, dubbo, kitex, go-zero, trpc, goframe,
    kratos, grpc, thrift): each `spring.<framework>.<name>` entry (or
    `spring.<framework>-<protocol>.<name>` for the multi-protocol ones) is built
    by a `Server` bean named after it. The starter exports the `Server`
    interface (`Build(ctx, name, config, runtime) (*Instance, error)`); the
    application supplies the bean and owns the full assembly. There is no
    selection key and no registered default — an entry without a `Server` bean
    of its own name fails construction — and the starter only wraps the
    `Instance` as the `gs.Server` the lifecycle sees. No starter grows
    middleware, tracing/metrics/access-log bridging, a log bridge, a health
    route, governance, registry wiring or an `enabled` toggle. The `Driver`
    interface is reserved for outbound clients. Only `http-server` still
    carries the middleware kit. Details in
    [starter/DESIGN.md §2.1](starter/DESIGN.md).
  - Do not propose adding governance, registration seams or middleware back to
    these libraries. The removal of dubbo's former bridges is recorded in §4.1.

### 6.6 The stability quintuplet

Every component in the ecosystem must meet a stability baseline of five:
① observability ② service discovery ③ load balancing ④ fault injection
⑤ service governance (2026-10-01).

- Shape = two primitives + three services: ① and ④ never change the normal-path
  behavior (① is the eyes, ④ is the hand — and without ① you cannot verify ④);
  ②③⑤ are the addressing and protection of every hop.
- To review a component, ask three questions: can it be seen? can it be
  fault-injected? can it be governed? — ① requires exposing observation points,
  ④ requires exposing injection points (together = must be verifiable); ②③⑤ =
  must be governable.
- Naming caution: "service governance" is used at two levels (the whole bundle's
  nickname / block ⑤); in docs call block ⑤ **resilience** (the code name), to
  avoid ambiguity.
- ③ vs ⑤ divide by *output*, not input: both consume runtime feedback; ③'s
  output is one target address (where), ⑤'s output is whether/how to make this
  call. Wiring ≠ conceptual classification (`Governance` carrying ③④⑤ is the
  container's authoritative wiring fact, not a claim they are one concept).
- Security is not in the quintuplet, on the premise of "internal trust";
  criterion = does it have a per-hop decision — cross-tenant / cross-BU /
  externally exposed / compliance requiring per-hop identity ⇒ either answer
  "config" or promote it to a sixth block.
- Configuration is not in the quintuplet (delivery is not a capability), but
  every block's thresholds / policies / fallbacks are config-driven (the
  governance center's policy source + hot reload); the docs must say this.
- In one line: the quintuplet is a capability, entirely driven by configuration
  (the governance center).

### 6.7 Dependency direction and abstraction trimming

- **User code must not use types from a starter.** If a third-party package
  wrapped by gs has a corresponding abstraction in `cloud/`, the user always
  uses the `cloud` type (triggers, options, worker functions); only when the
  third-party package has no `cloud` counterpart may the user touch starter
  types (2026-09-23).
- A starter's own job = provide the Server / bean wiring, bridge beans by name,
  and manage lifecycle.
- When auditing a starter's user-facing API, ask of each type "does `cloud` have
  this?" — if so, take the `cloud` type as the parameter; the starter does not
  rename-re-export.
- An API should not make the user memorize one more intermediate type: take the
  dependency package's own type directly (e.g.
  `scheduling.WithLock(l lock.Locker, key string, ttl time.Duration)`), never an
  adapter / minimal interface invented to "keep this package zero-dependency".
- **Do not add public abstractions with zero consumers** — single-implementation
  interfaces, byte-identical pass-through adapters, inputs with no consumer.
  Existing single-implementation interfaces and cross-family repetition are
  deliberate headroom for a second implementation: leave them alone when
  simplifying (2026-12-21). "No consumer" must be counted down to bean
  uniqueness, not just business reads (a multi-instance starter registering
  `health.Indicator` with `.Name(...)` has a real consumer — the container's
  dedup) (2026-09-23).

### 6.8 Global registries and bean escape

- Criterion (2026-09-13, superseding "a package init registering a type-level
  constructor is legitimate"): when the same contract already has an
  in-container precedent (`map[string]discovery.Discovery`, a named Driver bean,
  a `source.Source` injected into the same wiring bean), a global registry is
  a leftover, not a legitimate form.
- The real anti-pattern: a container-created instance escaping into a
  package-level global (a bean ctor self-registering + a global `Get` service
  locator). On this ground `cloud/messaging`'s `RegisterDriver`/`GetDriver` and
  `cloud/security`'s `RegisterValidator`/`GetValidator` were deleted (moved to
  beans), and `starter-casbin`'s `RegisterAdapter`/`Watcher` became config
  `adapter`/`watcher` = bean names (2026-09-08).
- Three global registries were kept after an audit; they are recorded under
  "Kept unchanged" in §4.1.
- Before deleting public API, read [STATUS.md](STATUS.md). The whole stack is not
  released yet, so a public API deleted now needs no version bump.
- The config-source family (`conf.RegisterProvider` in init) is not a
  to-be-governed escape but a structural seam: `spring.config.import` is parsed
  before the container exists (the container is built from this config — chicken
  and egg), so the cross-phase stitch can only be process-level. Do not propose
  making it per-container. Package-level mutable `xxxController` variables have
  all been deleted (replaced by an init closure calling `(&xxxCtrl{}).Load`, a
  method-value closure holding state).
- `dubbo`'s mapconfig `singleton` stays: it adapts to dubbo-go's process-level
  global world (gs's write and the dubbo extension factory's read must be the
  same instance).
- By-name optional bean injection: `TagArg(name)` injects by name; to pass nil
  for an empty key use `ValueArg((persist.Adapter)(nil))` (a typed nil
  interface) — do **not** fall back to `TagArg("?")` here, because a by-type
  nullable grabs an unrelated bean of the same type. Conversely, when the
  extension point itself is optional and no config key names it (for example
  `scheduling.Server` collecting `Jobs` through `autowire:"?"`), use
  `TagArg("?")` and nil-check; do not register a no-op default bean with
  `OnMissingBean` for it — `OnMissingBean` is reserved for capabilities with a
  real default implementation.
- `ModuleFunc`'s parameter is fixed as `(ctx, r, p)`; `BeanProvider` only has
  `Provide`, which takes no context — a bean binds its constructor context
  explicitly with `gs.ContextArg()` — and there is no imperative by-name bean lookup; every
  by-name injection goes through the ctor's `TagArg`.

### 6.9 The `experimental/` directory

- `experimental/` means "the maintainer has not yet reviewed it", not
  "immature / substandard". Completing a capability does not target "moving out
  of experimental".
- To promote an experimental module, add tests, run the example smoke, and
  finish the docs — do not change the directory or do a "GA relocation"
  refactor; whether it moves out is the user's review call.
- Moving is two-way: the experimental area is neither exit-only nor a promotion
  queue; whether something moves is decided by the user family by family — do
  not infer it.
- Do not infer from "the core is in `cloud/`, not experimental ⇒ the starter
  belongs in `starter/`" — that rule does not hold.
- The experimental area holds both "unreviewed" and "non-production tool"; that
  ambiguity is not yet adjudicated — do not write a contract for it or move
  things on your own.
- Moving a module carries: `go.work` paths, `replace` relative depth, and every
  module's USAGE/README self-reference paths and imports repo-wide.

### 6.10 Maintainer tooling vs. the user surface

- go-spring's own maintainer tooling and the tooling for user projects must be
  separate: do not register maintainer / in-repo commands in the `gs` builtins
  map (`gs/gs/main.go`, which feeds `gs --help`).
- Maintainer tooling lives in `scripts/` (when real Go logic is needed, write a
  `package main` under `scripts/<tool>/` and run it with `go run`, e.g.
  `scripts/bomtool`). Note `gs/gs/cmd/` is `package cmd`, the user subcommand
  library, not a maintainer slot. Mark a maintainer tool in its cobra Short/Long:
  "maintainer-only; not part of the gs user toolkit".
- BOM version governance (`versions.yaml` baseline, `scripts/versions.sh
  {check|diff|apply <module>}` wrapping `scripts/bomtool`) is maintainer-only and
  does not enter the user-visible `gs` binary.
- If maintainer tooling is later shipped to external adopters, use the
  `gs-<name>` external-tool model (`main.go` `tool.Call`, discovering `gs-*` on
  PATH), not a built-in subcommand.
- Before adding any command to builtins, ask: is this go-spring's own
  maintenance, or the user's project?

### 6.11 Standing decisions

Cross-module decisions already made, recorded here so they are not re-litigated;
the mechanism detail lives in the owning module's doc.

- **MQ binder paths go through the same admission/executor seam as the direct API**
  (`resilience.Manager.Wrap`); governance applies by target resource, not by
  call path; the per-instance switch is on by default and can be turned off
  (2026-08-28).
- **Registration self-healing:** after an etcd lease keepalive death / zk session
  expiry, re-register automatically (a fixed 1s retry, exit only on
  `Close`, 2026-12-31); consul self-recovers via `UpdateTTL` and needs no change (2026-08-28).
  Skeleton preference: prefer a family-shared skeleton; if starters implement it
  independently, write a small local helper rather than a new cross-module
  dependency.
- **casbin:** `policy` and `adapter` are mutually exclusive, fail fast — *unless*
  the docs explicitly support a "file load + library persist" mode, in which case
  do three states (2026-08-28).
- **General rule:** delete dead config, fail loudly on semantic conflicts, turn
  silent failures into WARN / ERROR (2026-08-28).
- **There is one observability pipeline, the global one in `starter-otel`, and
  nobody builds another.** A protocol starter grows no tracing, metrics or
  access-log bridge of its own (see §6.5). An application that adds observability in
  its own `Server` bean connects to that same pipeline, and the code must not
  contain an emission point it created itself, such as its own `otel.Tracer`.
  `scripts/check-observability.sh` does the checking (revised 2026-12-19).
- **Admin-plane auth = a shared guard** (`cloud/security.Guard`, no JWT); the
  admin-ui activation semantic = configuring `addr` activates it.
- The "governance is call-path-independent" extension: the admission authority covers the
  unified "transparent protection per request" posture.
- **Deployment traits are read from the environment, not the property layer.**
  A switch that describes the deployment environment — mesh mode
  (`GS_MESH_MODE` in `cloud/mesh`), sidecar detection — stays out of application
  configuration: the same artifact is deployed in and out of the mesh and the
  operator sets it, so it is not a config key. Application configuration —
  anything an author tunes in a config file — goes through `value` / `conf`
  binding. A deployment trait is read directly from the process environment
  (`os.Getenv` / `os.Environ`) at its one consumer, with a comment saying why
  it is not a property (2026-12-31).

### 6.12 Design maxims

The non-obvious rules the codebase keeps converging on. Each one is a standing position,
not a tutorial; the "why" is the precedent that makes it cheap to keep.

- **A layer's state lives as long as the object it wraps; its instruments live as long as
  the process.** State belongs to the wrapped object. OTel keys an instrument by
  name/description/unit/kind process-wide, so a per-instance copy is invisible at best
  and wrong for an observable gauge. The rules that go with it (how a gauge is
  registered, who unregisters it) are in [starter/DESIGN.md §3](starter/DESIGN.md).
- **The caller declares expectations; the executor writes observations back.** Declarations
  travel by value and results go through a `*Recorder` — the same split as Kubernetes
  spec / status. Do not mix the two in one object.
- **Parallel roots never import each other; they decouple through a shared transport
  (source).** Like Envoy's xDS, where each resource class is watched independently.
  Cross-importing roots is the only way to create an import cycle here.
- **Validate format at construction; decide semantics at runtime.** `Validate()` checks
  that arguments are well-formed. Matching outcomes, ambiguity and shadowing are runtime
  semantics and must not be pushed into validation.
- **Never store a state that can be derived from the call result.** Prometheus'
  "derive, don't report": the call result is the single source of truth, and any extra
  state surface only goes stale under concurrency.
- **Important means always-on; unimportant means don't build it; no on/off switch either
  way.** Kubernetes has no switch to turn the metrics server off. A config toggle is a
  second behaviour that must be tested and documented.
- **Layer by what a component knows: direction, document source, or neither.**
  Knows the direction → dataplane; knows where the document comes from → controlplane;
  knows neither → capability. Never layer by object role.
- **Each governance stage documents its own precedence.** A stage may order
  interface-level and service-level rules differently from its siblings, but the
  order must be stated in that stage's comment. The current rule is
  most-specific-wins with a service-level fallback; changing matching starts by
  reading that stage's comment, not by assuming another stage's rule.
- **Retry belongs to governance alone.** An adapter never writes its own
  transient-error predicate; it may only widen the default set (`RetryOn`). A
  caller may only narrow it (for example `resilience.NoRetry(ctx)`); nobody adds
  a fallback "just in case".
- **Health probes bypass the governance chain.** A probe picks one servable
  endpoint, dials it, and completes the round — no breaker, retry or fault. It is
  a shallow readiness read with a ctx-owned timeout, and it settles as ordinary
  evidence against the peer.

## 7. Related Documents

- [AGENTS.md](AGENTS.md) — output format, the rule map, and maintaining conventions.
- [AI_COLLABORATION.md](AI_COLLABORATION.md), [CODING_GUIDELINES.md](CODING_GUIDELINES.md)
  — the AI collaboration rules and the coding guidelines.
- [starter/DESIGN.md](starter/DESIGN.md) — the five starter archetypes and every
  cross-cutting constraint (the deepest ruleset in the repo).
- [cloud/governance/README.md](cloud/governance/README.md) — the governance
  runtime's plane layout and dependency direction.
- [contrib/DIRECTORY_CONVENTIONS.md](contrib/DIRECTORY_CONVENTIONS.md) — contrib
  example layout and naming.
- [spring/README.md](spring/README.md), [log/README.md](log/README.md),
  [layout/DESIGN.en.md](layout/DESIGN.en.md) — per-module internal design.
- [layout/docs/agent-rules/common-rules.en.md](layout/docs/agent-rules/common-rules.en.md)
  — the template project's design principles and code hygiene; its coding style
  points at this repository's coding guidelines.
- [PRINCIPLES_CN.md](PRINCIPLES_CN.md) — the design principles, answering why each
  rule is the way it is (Chinese only).
- [STATUS.md](STATUS.md), [KNOWN_ISSUES.md](KNOWN_ISSUES.md) — the status of the
  project and of each family, and the known issues.
- [MANIFESTO.md](MANIFESTO.md) — the long-term "Process as Code" direction.
