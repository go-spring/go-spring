# Go-Spring: Make Go Service Development as Simple as Spring Boot, and Then Some

> **Project status: unreleased.** The stack is still being polished: APIs and boundaries may change, and large-scale breaking changes are allowed — principles take precedence over compatibility. See [STATUS.md](STATUS.md).

<div align="center">
 <img src="https://raw.githubusercontent.com/go-spring/go-spring/master/logo@h.png" width="140" alt="logo"/>
</div>

## What Go-Spring Is

Go-Spring is the application assembly layer for Go. It owns no protocol and no transport; what it does is put a service's parts together, configure them, and keep them governed. It borrows twenty years of Java Spring's dependency injection and Starter ideas and redoes them in Go's own way, and you do not need to know Spring to use it: every Bean below is an ordinary Go struct, and a Starter is one import line.

It has one rule of its own, which is also the sharpest difference from Java Spring: wiring lives in code, and configuration only binds parameters. Bean-to-bean relationships are written out explicitly in Go, with no annotation scanning and no XML; config files decide runtime parameters, never program structure. dubbo-go, Kitex, Kratos, go-zero, Gin and gRPC each appear here as an ordinary server library, wired in through the same lifecycle as Redis or MySQL and driven by its own native config. Go-Spring picks no side and translates nothing.

## Your main.go Today

You write a Go service. It gets Redis, MySQL, Kafka, Gin, gRPC. Each one is good, and each one ships its own config, its own timeouts, its own logs. Go's standard library deliberately hands off at the application level; DI libraries do injection only; framework ecosystems like Kratos and go-zero are complete but want you to take their transport and layout wholesale; and the component libraries do not know one another, not even on where config lives. So every team hand-writes the following in main.go, and every service writes it again:

```go
func main() {
	cfg := loadConfig() // parse yaml and env yourself
	db, err := gorm.Open(mysql.Open(cfg.DSN))
	if err != nil {
		log.Fatal(err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	_ = rdb.Set(ctx, "warm", true, time.Minute) // timeout? your call

	r := gin.New()
	r.GET("/users/:id", getUser) // retry on db failure? write it yourself

	srv := &http.Server{Addr: cfg.Addr, Handler: r}
	go srv.ListenAndServe()
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit // graceful shutdown, your own; probe-vs-drain order, look it up
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	_ = rdb.Close()
	_ = db.Close()
}
```

## The Same Service in Go-Spring

```go
package main

import (
	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-mysql" // importing is wiring: pool, lifecycle, governance, metrics
)

type UserService struct {
	DB *gormcore.DB // injected by type; address, pool, timeout and retry come from config
}

func (s *UserService) Get(c *gin.Context) { /* business logic only */ }

func init() {
	gs.Provide(&UserService{}).As[gs.Rooter]()
	gs.Provide(func(svc *UserService) StarterGin.RegisterFunc {
		return func(_ string, srv *StarterGin.Instance) error {
			srv.Engine().GET("/users/:id", svc.Get)
			return nil
		}
	})
}

func main() {
	gs.Run() // config, wiring, readiness, graceful shutdown, all in this one line
}
```

```properties
# conf/app.properties — parameters only
spring.gin.api.addr=127.0.0.1:8080
spring.gorm.primary.addr=127.0.0.1:3306
spring.gorm.primary.db=app
```

Every hand-written block in that earlier main.go has a fixed home here: the initialization chain became constructor parameters, config parsing became the config engine, timeouts and retries became governance rules, and metrics and logs became one outlet. The six sections below take those homes one at a time and explain why each is built the way it is.

### 1. Initialization Chain → Constructor Parameters

Dependencies are the constructor's parameters, and the container wires by type, with no annotation scanning and no XML. Go-Spring deliberately does not do `@Primary`. If a type has several candidates, the container refuses to guess: it fails and lists every candidate with its name and location. There is a very common trap in Spring here. Someone casually adds `@Primary` to one bean, half a year later another team registers a second implementation, and every injection point silently switches over while both compile and startup stay green. In Go-Spring that cannot happen.

The lifecycle is the framework's as well. A Runner runs once and finishes, a Server stays up, and on shutdown the readiness probe is dropped first and traffic drains second. During a K8s rolling update it takes a few seconds for the endpoint to leave the Service; if the pod stops listening the moment it gets SIGTERM, every request that lands in those seconds is lost. A failed startup takes the same shutdown path with a non-zero exit code, and logs flush last, so the reason for the failure is never lost. Gin, Echo, Hertz, go-zero, GoFrame, Kratos, gRPC, Kitex, Thrift, tRPC and Dubbo, all 12 frameworks, work this same way. The container is described in [spring/README.md](spring/README.md), the starter constraints in [starter/DESIGN.md](starter/DESIGN.md).

So assembly settles who constructs whom. Once constructed, where do the parameters come from, and what happens when they change?

### 2. Config Parsing → Config Engine

Where a value came from is fixed and answerable. CLI, environment, profile files, app files and defaults have a set order, and every source's raw snapshot can be pulled back out. If `server.port` is 8080 in production, you can find out that it was overridden by the environment variable `GS_SERVER_PORT`, rather than being the 8000 written in the config file.

Hot reload never leaves a half-old, half-new state. Say someone pushes a new port value to Nacos and types -1. Validation fails, the whole refresh is discarded, and Port in the process keeps its old value. A typical hot-reload implementation assigns fields one by one, so the field may already be -1 and only blows up the next time something reads it. Details are in [spring/conf](spring/conf/doc.go).

Parameters are settled. At runtime, how long Redis may wait and how many times a failed Kafka send retries, who decides that?

### 3. Timeouts and Retries → One Governance Rule Set

Today each client decides for itself. Platform-side governance, meaning Polaris, Sentinel or a service mesh, stops at service-to-service traffic; framework-built governance only covers its own calls. So the part of a service that is actually chaotic is precisely the clients: Redis, GORM, Kafka.

Go-Spring sends 16 production client starters through one governance entry point:

```mermaid
flowchart LR
    D[One governance rule document<br/>timeout-retry · rate limit · circuit breaker<br/>load balance · admission · fault injection] --> R[Runtime.ExecutorFor]
    R --> Redis
    R --> GORM
    R --> Kafka
    R --> MQ[RocketMQ · Pulsar<br/>RabbitMQ · NATS · MQTT]
    R --> DB[MongoDB · ES · Cassandra · IoTDB<br/>Neo4j · TDengine · S3]
    R --> HTTP[HTTP client]
```

```yaml
services:
  - service: redis:cache          # service label; every client spells it the same way
    rules:
      - timeout: 100ms
        retry: { max-retries: 2, initial-interval: 50ms, multiplier: 2 }
      - action: GET               # one operation; the more specific rule always wins
        timeout: 50ms
```

Rules come in six kinds, timeout-retry, rate limit, circuit breaker, load balance, admission and fault injection. Each kind has its own document and hot-reloads on its own, so a bad rate-limit edit cannot also break timeouts. If the control plane is unreachable at startup, the process simply fails to come up rather than running for hours with an empty rule set that nobody notices. Pushes are verifiable too: `GET /actuator/governance` reports `applied == seen` for each kind, so push version 3 of the rate-limit document, see seen 3 and applied 3, and version 3 is what is running.

There are two deliberate trade-offs. The circuit breaker sits above load balancing and samples "did this call succeed" rather than "did one endpoint attempt succeed", so ejecting a bad endpoint never trips the whole service. Inbound has no circuit breaker, because instance-level reject-all has no safe blast radius. The ejection parameters are a concrete set of numbers: eject after 2 dial failures or 5 request failures, suspend for 30s to start with, double on each repeat up to a 300s cap, eject at most 10% of instances at a time, and stop ejecting once healthy instances drop below 50%. Each one lines up with Envoy's outlier detection. Design and code are in [cloud/governance](cloud/governance/README.md).

The rule was pushed. Did it take effect? That is a question for metrics and logs. And every library names its metrics differently.

### 4. Metrics and Logs → One Outlet

After you swap Kafka for Pulsar, are your dashboards still readable? After you trade one cache for another, do the alerts still mean anything? Usually not, because every library names its own metrics, third-party logs go their own way, and trace_ids do not line up.

Go-Spring's approach is that clients declare and do not instrument. Each client only states what the operation is, and signals come out of one single outlet. Every protected call emits the same set of things: one span, two duration histograms (one for the call, one per attempt), an in-flight-request gauge, and one access log line, with the access log and the metrics both carrying a status. Anything missing is a defect. Same-kind components share one set of names, following OpenTelemetry's conventions, so trading Kafka for Pulsar leaves the dashboards unmoved. Only enumerable attributes go into metrics; unbounded ones go into spans and logs only. `db.system` is bounded, so it can go into metrics. `db.statement` is unbounded, since every SQL statement is different, so it goes only into spans and logs. That way metric cardinality cannot blow up.

Logging is one Tag and seven sources. Business code holds a single `*Tag`, and when configuration refreshes the framework atomically rebinds the logger underneath, so you change levels in production without a restart. Six adapters, meaning zap, zerolog, logrus, logr, gRPC and hclog, bridge third-party logs into the same pipeline, so the trace_id in your business log and the trace_id in a GORM error are the same one. The spec is in section 3 of [starter/DESIGN.md](starter/DESIGN.md), the logging model in [log/README.md](log/README.md).

That `applied == seen` endpoint is where the governance section's "the version you pushed is the version running" comes from. Which all sounds fine. Based on what?

### 5. Based on What → Three Layers of Machine-Run Evidence

For a framework that integrates dozens of third-party components, the question that matters most is "based on what do you say they all work?". Most projects answer "we use it, it's fine". Go-Spring's evidence comes in three layers, every one of them machine-run.

The first layer is a wiring-graph precheck. 169 examples ship `gs.Validate()`, which loads config and runs condition and dependency validation without constructing any bean, and tells you in milliseconds whether the wiring is intact. The errors it reports are graph-level ones: a missing bean, an ambiguous candidate, a dependency cycle, a constructor parameter that cannot be bound from config. All of these are things that would blow up after startup but can be seen here beforehand.

The second layer is self-asserting smoke. There are 178 `check.sh` scripts, all `set -e`, and if the example does not print `SMOKE OK` it has failed. "Looks like it came up" does not count.

The third layer is real backends plus cross-platform probes. Every night 8 CI jobs hit real Nacos, Polaris, Consul and etcd. The probes exist to prove what no single starter can: that an instance registered by an external client is visible to Go-Spring, so nobody is writing it and reading it back themselves; that an instance deregisters on SIGTERM and disappears after kill -9; and that one binary switches backends by changing config alone.

Control-plane support is graded as follows. The full table is in [starter/SUPPORT.md](starter/SUPPORT.md).

| Platform | Config | Discovery | Governance source | How it is verified |
|---|---|---|---|---|
| Nacos / Polaris / Consul / etcd | **Tier 1** | **Tier 1** | **Tier 1** | every CI run hits a real backend; a break blocks release |
| ZooKeeper / Vault / Kubernetes | Tier 2 | Tier 2 | Tier 2 | each starter's own `check.sh`, run by hand |
| Apollo | Tier 3 | — | — | unit tests only |

Tier 1 means exactly what it says, and the versions are pinned: Nacos 2.4.3 and 3.2.2, Polaris 1.19, Consul 1.21.5, etcd 3.5. Commercial managed offerings, meaning MSE and TSE, have not been verified, so the claim is "compatible with the open-source protocol", not "supports it". The probe list is in [contrib/conformance](contrib/conformance/README.md).

The evidence is machine-run. Machines can run it because the conventions were written down.

### 6. Conventions → Written Next to the Code

How a project expects code to be changed usually lives in senior engineers' heads and a scattered wiki. It drifts as the team grows and vanishes as people leave. Once AI starts writing code, this stops being an efficiency problem and becomes a correctness problem, because an agent can only guess.

Go-Spring writes its conventions down next to the code. The repo has 180 USAGE, DESIGN and AGENTS docs, in English and Chinese, from shared templates. 149 of them are USAGE docs, one per starter, each holding the complete config table and a runnable example; 24 are DESIGN docs that explain why things are the way they are. For an agent picking up a starter, those two files are enough. Then there are 94 schema.json files, derived by gs-schema from the Go Config structs rather than written by hand; CI compares them on every push, and changing code without regenerating turns the build red. The /gs Skill hands the plan-execute-deliver loop to an agent; it reads AGENTS.md and CODING_GUIDELINES before touching anything, and fails on the spot if an IDL changed without regeneration.

## How Big, How Long

This is not a new project; it has been going since 2019. What it looks like today, in numbers:

> **68** production starters · **12** web/RPC frameworks integrated as peers · **16** clients under one governance rule set · **3** layers of machine-run evidence · **182** convention docs next to the code

The repository is a six-layer structure with one-way dependencies, and every starter is its own Go module:

| Layer | Role | Projects |
|---|---|---|
| Foundation | Zero-dependency utilities and the structured logging engine | [`stdlib`](stdlib/), [`log`](log/) |
| Core | IoC container, config engine, lifecycle, nothing else | [`spring`](spring/) |
| Abstractions | Container-free governance, discovery, cache, lock and messaging | [`cloud`](cloud/) |
| Integration | Third-party SDKs plus gs wiring | [`starter/`](starter/) |
| Tooling | CLI, codegen, mocking, governance console, schema, AI skill | [`gs/`](gs/README.md), [`skills/gs`](skills/gs) |
| Verification | Cross-platform conformance probes and the project template | [`contrib/conformance`](contrib/conformance/), [`layout`](layout/) |

One rule of thumb keeps the layering clean: abstractions go in cloud, third-party SDKs and gs wiring go in a starter, and pure semantics that depend on no ecosystem go in stdlib. Put another way, a starter wires, cloud abstracts, and spring runs.

The division of labor with RPC frameworks, in one table:

| | RPC / microservice frameworks | Go-Spring |
|---|---|---|
| Category | Owns transport, service model, codegen | Assembly, config, lifecycle, governance |
| Configuration | Each ships its own | One layered engine drives every component |
| Governance | Only its own calls | One rule set for every outbound client |
| Programming model | Must use its interfaces and layout | Standard `net/http`, plain structs, your layout |
| Use alone | Yes | Yes, the core depends on no RPC framework |

An RPC framework answers "how do services call each other". Go-Spring answers "how is an application assembled, configured, governed and kept maintainable". A production service usually needs both, which is why Go-Spring integrates those frameworks rather than competing with them. For the DI-framework line, meaning Wire, fx and dig, the comparison is in section 11 of [spring/README.md](spring/README.md#11--comparison-with-other-frameworks).

## Ecosystem and Tooling

The domains the 68 production starters cover; the full tour is in [starter/README.md](starter/README.md):

- 12 web and RPC frameworks: Gin, Echo, Hertz, go-zero, GoFrame, Kratos, gRPC, Kitex, Thrift, tRPC, Dubbo.
- 11 databases: MySQL, PostgreSQL, SQL Server, ClickHouse, SQLite, MongoDB, Neo4j, Elasticsearch, Cassandra, TDengine, IoTDB.
- 6 message queues: Kafka, Pulsar, RocketMQ, RabbitMQ, NATS, MQTT.
- 7 config centers, 5 registries, 5 distributed-lock backends, plus the Redis and BigCache caches, S3 object storage, and scheduling.
- Observability and ops: OpenTelemetry, pprof, Actuator, Admin UI, and a declarative HTTP client generated by gs-http-gen.
- A company baseline, starter-luohua, which composes an organization's defaults into one module. Blank-import it and the service is on company conventions, and every piece can be overridden on its own.

Another 24 starters are experimental, covering transactions, security, task queues, a gateway and more. They run, but the APIs will still move; the list is in [starter/experimental](starter/experimental/).

The toolchain lives under gs, described in [gs/README.md](gs/README.md):

| Tool | What it does |
|---|---|
| `gs` | Scaffold a project, add components; 20 server variants come out at once |
| `gs-http-gen` | Generate server and declarative client from IDL, at build time not runtime |
| `gs-mock` | Generic mocking; concurrent tests do not crosstalk |
| `gs-console` | Local web workbench for governance rules |
| `gs-schema` | Derive config schema from Go code; CI keeps it from drifting |

## The Boundaries, Up Front

- The project is not released. APIs and boundaries will change; breaking changes are allowed, and principles come before compatibility.
- The per-push CI runs static checks only and does not run `go test`, because most starters need containers for their tests. Unit tests run per module. Real-backend smoke is nightly, not a PR gate.
- The RPC family's observability is still mid-migration; self-built spans are not yet all routed through the single emission point.
- What is explicitly not built is listed in [KNOWN_ISSUES.md](KNOWN_ISSUES.md), including removed components and why.

## Is This for You

If you write Go services with five or six dependencies and would rather not write that main.go again in every one of them, this project is for you. If all you have is a fifty-line tool, the standard library is enough and Go-Spring will not help much.

The direction is not "more features for their own sake", but making this foundation complete and dependable enough that a Go team stops rebuilding one. That comes down to four things: closing the long tail of integrations, getting every component into the same governance and observability model, keeping the application-level API stable after release, and making the conventions machine-readable.

If you build Go services for a living, this is a seat worth filling together. Every integration you contribute is one fewer internal wrapper someone else has to write.

## Get Started in One Minute

```bash
# 1. Install the gs tool (installs gs and gs-mock; GOBIN must be on PATH)
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/go-spring/go-spring/HEAD/gs/gs/install.sh)"

# 2. Create a project (add --http --grpc --gin ... as needed; gs init --list-features shows all)
gs init --module github.com/yourname/yourproject

# 3. Run it
go run main.go
```

## Documentation

| Document | Description |
|---|---|
| [Overview](website/en/docs/0.overview/) | Introduction, AI engineering philosophy, Claude Code best practices |
| [Getting Started](website/en/docs/1.getting-started/) | Project creation, development, running |
| [Guides](website/en/docs/2.guides/) | Configuration, IoC, lifecycle, logging, HTTP server, components, testing, http-gen |
| [Examples](website/en/docs/3.examples/) | Complete example index |
| [Integrations](website/en/docs/4.integrations/) | Detailed integration docs for each starter |
| [FAQ](website/en/docs/5.faq.md) | Frequently asked questions |
| [Contributing](website/en/docs/6.contributing.md) | How to contribute |
| [Changelog](website/en/docs/7.changelog.md) | Version history |

Every starter directory has its own README and USAGE docs and a runnable example, and the docs closest to the truth live there.

If you prefer learning through complete, progressive examples, take a look at [go-spring-first](https://github.com/lvan100/go-spring-first), which collects 10 getting-started examples.

## Contributing

How do you become a contributor? Submit a meaningful PR or feature request and have it accepted. Details are in [CONTRIBUTING.md](CONTRIBUTING.md).

A few places to start, roughly in order of effort.

- You can report a rough edge, for example a component whose config, governance or observability does not match the rest of its family.
- You can sync the docs. Every module ships an English/Chinese pair, they do drift, and translations count as contributions.
- You can write a README for a starter that lacks one, following [starter/USAGE_TEMPLATE.md](starter/USAGE_TEMPLATE.md) and the closest existing starter.
- You can write an example under the corresponding starter that combines several starters and is verified end to end.
- You can add a Starter for a backend you already use, following [starter/DESIGN.md](starter/DESIGN.md) and the closest existing starter.

## Community

<table style="border: none;">
<tr style="border: none;">
<td style="text-align: center; border:none;"><img src="https://raw.githubusercontent.com/go-spring/go-spring-website/master/qq(1).jpeg" width="*" height="180" alt="QQ Group QR"/></td>
<td style="text-align: center; border:none;"><img src="https://raw.githubusercontent.com/go-spring/go-spring-website/master/go-spring-action.jpg" width="*" height="180" alt="WeChat Official Account QR"/></td>
</tr>
<tr style="border: none;">
<td style="text-align: center; border:none;">QQ Group: 721077608</td>
<td style="text-align: center; border:none;">WeChat: GoSpring实战</td>
</tr>
</table>

## Donation

<img src="https://raw.githubusercontent.com/go-spring/go-spring/master/sponsor.png" width="140" />

To drive the continuous growth of Go-Spring, we warmly invite your support. Your donation will help us iterate faster, improve the ecosystem, and strengthen the community.

## Star History

<img src="https://api.star-history.com/svg?repos=go-spring/go-spring&type=Date" width="600" alt="Star History"/>

## License

Go-Spring is released under version 2.0 of the [Apache License](LICENSE).
