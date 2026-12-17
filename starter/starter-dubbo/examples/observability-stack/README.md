# dubbo-go — Triple (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [Dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/) `GreetService`
example generated from a **protobuf** IDL via `protoc-gen-go-triple`, then
wired the Go-Spring way via the reusable **starter-dubbo** library: the
provider supplies a `Driver`, `spring.dubbo.global.config-file` points at
a native `dubbogo.yaml` (application identity, etcd registry, metrics and
tracing are all configured there), and `gs.Run()` drives the lifecycle of the
`gs.Server` bean created for the entry. `docker-compose.yml` brings up etcd,
Prometheus, Jaeger, Loki and Promtail, so metrics and traces land in real
backends rather than a stdout exporter.

It uses the **Triple** protocol — Dubbo's flagship protobuf-over-HTTP/2
transport that is wire-compatible with gRPC — and wires in an **etcd registry**
for real **service registration & discovery**: on startup the provider
registers `greet.GreetService` into etcd; the consumer never learns the
provider's host:port and instead resolves a live address from the same etcd.
This is the microservice governance Dubbo advertises — not the earlier
registry-less direct connection.

This is the companion to the classic Dubbo/Hessian2 variant in
[`../classic-dubbo`](../classic-dubbo). Triple is the recommended protocol in dubbo-go v3;
Hessian2 is kept for interop with Java Dubbo services.

This is a runnable example, **not** a reusable starter module.

## Verification

The smoke test brings up etcd plus Prometheus/Jaeger/Loki/Promtail, starts the
provider and the consumer, and asserts the Triple round-trip over etcd
discovery, that `/metrics` serves dubbo metrics, and that the backends stay up.
It checks endpoint + liveness; confirming the data is queryable is manual.

## Topology

```
                ┌──────────────┐
   register     │     etcd     │   discover
  ┌────────────▶│  :2379       │◀────────────┐
  │             └──────────────┘             │
  │ greet.GreetService                       │ resolve provider addr
  │ → tri://<host>:20000                     │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀───────── RPC ─────────│  consumer  │
│ gs.Run()   │      Greet(name)       │ one-shot   │
│ :20000     │──────────────────────▶│ assert+exit│
└────────────┘       echo name        └────────────┘
```

## Layout

```
starter/starter-dubbo/examples/observability-stack/
├── idl/greet.proto          # Protobuf IDL
├── idl/greet.pb.go          # protoc-generated messages (DO NOT EDIT)
├── idl/greet.triple.go      # Triple-generated stubs (DO NOT EDIT)
├── idl/gen-code.sh          # regenerates idl/*.go from the IDL
├── provider/handler.go      # GreetProvider + Driver (service registration; registry/metrics/tracing come from conf/dubbogo.yaml)
├── provider/main.go         # gs.Run(); long-lived, registers into etcd
├── provider/conf/app.properties  # provider config (listen address + log file; registry/metrics/tracing are code options)
├── consumer/main.go         # gs-wired consumer: the starter's *client.Client + one reference bean; asserts and exits
├── consumer/conf/app.properties  # consumer config (HTTP server off + log file + native config file)
├── consumer/conf/dubbogo.yaml    # application name + etcd registry + consumer metrics/tracing
├── docker/                  # Prometheus & Promtail config for the default backend stack
├── docker-compose.yml       # default stack: etcd + Prometheus + Jaeger + Loki + Promtail
├── stacks/                  # alternative backend stacks (collector fan-out, LGTM, Elastic)
└── scripts/smoke-test.sh    # smoke test [stack]: bring up backends+provider, run consumer, tear down
```

## How it was generated

```bash
# tools (once)
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install github.com/dubbogo/protoc-gen-go-triple/v3@latest

# generate messages + Triple stubs from the IDL (or just run ./idl/gen-code.sh)
protoc --proto_path=idl \
  --go_out=paths=source_relative:./idl \
  --go-triple_out=paths=source_relative:./idl \
  idl/greet.proto
```

The generator produces `greet.pb.go` and `greet.triple.go` in `idl/`, which
is shared by both the provider and the consumer. Re-running `./idl/gen-code.sh`
regenerates only those files without touching the refactored business code.

> Note: on a go1.26 toolchain whose `runtime.Version()` carries an experiment
> suffix (e.g. `go1.26.1-X:jsonv2`), `protoc-gen-go-triple` v3.0.3 panics while
> parsing the version. Rebuild it from source with the version string
> truncated to its numeric part.

## The refactor: native Dubbo-go → Go-Spring + registry

| Concern         | Dubbo-go scaffold                          | Go-Spring version                                                              |
| --------------- | ------------------------------------------ | ------------------------------------------------------------------------------ |
| Startup         | `srv.Serve()` blocks in `main()`           | starter registers one `gs.Server` bean per instance; `gs.Run()` drives Run/Stop |
| Handler wiring  | `RegisterGreetServiceHandler(svr, &impl)`  | the application's `Driver` bean, which registers the service |
| Server enable   | always on                                  | one `gs.Server` bean per `spring.dubbo.server.<name>` entry (`addr`, `protocol`)   |
| Port            | hard-coded default                         | `${spring.dubbo.server.api.addr}` from `conf/app.properties`                |
| Registration    | none (direct)                              | `registries:` in conf/dubbogo.yaml → etcd                                               |
| Discovery       | consumer `WithClientURL("host:port")`      | starter's `*client.Client` + one reference bean, resolves by interface name from etcd |
| Shutdown        | process-owned                              | graceful shutdown by Go-Spring (SIGTERM → `Stop()`, deregisters from etcd)     |

The `gs.Server` adapter lives in the reusable **starter-dubbo** module, which is
the crux: Dubbo-go's `Serve()` binds the listener, registers the provider into
etcd, and then blocks forever, so the starter runs it in a goroutine started
only after `sig.TriggerAndWait()`, while `Run` parks on a done channel that
`Stop()` closes to hand control back to Go-Spring's shutdown.

The consumer only supplies the etcd address (as `dubbo.WithRegistry(...)` on
its own instance), never the provider's: the interface name `greet.GreetService`
is baked into the Triple-generated stub, and Dubbo uses it to find a live
provider in etcd and call it. Because Triple ships a code-generated stub, the
consumer builds one from its `*client.Client` (`greet.NewGreetService(cli)`)
and calls `svc.Greet(ctx, req)` directly — no reflective `conn.CallUnary` like
the Hessian2 sibling.
## Choosing a registry

This example standardizes on **etcd** for easy cross-comparison with the other
examples in this collection. Dubbo-go natively supports **Nacos**, **ZooKeeper**, and
**Polaris** as well: swap the `registry.WithEtcdV3()` option in
`provider/handler.go` and `consumer/main.go` for `registry.WithNacos()` /
`registry.WithZookeeper()` / `registry.WithPolaris()` with the matching
`registry.WithAddress(...)` (the `../discovery-*` examples show each one). With
Nacos you can also inspect the registered services directly in its built-in
`:8848/nacos` console.
## Configuration

The provider and consumer each own a `conf/app.properties` under their own
directory (`provider/conf/`, `consumer/conf/`); at startup each process chdirs
into its own directory (see `main.go`) and loads its file. The two share the
same registry, application name, and tracing setup, but differ where they must
not collide — the metrics port and log file — so no runtime env-var overrides
are needed. The snippet below is drawn from the provider's file.

```properties
# Disable the built-in HTTP server; the provider exposes only Dubbo and the
# consumer runs server-less.
spring.http.server.enabled=false

# The dubbo server only starts when its address is configured.
spring.dubbo.server.api.addr=127.0.0.1:20000
spring.dubbo.server.api.driver=api
spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.protocol=tri
```

Everything else is a dubbo-go native block in each side's `conf/dubbogo.yaml`:
the etcd registry and the metrics / tracing settings. The consumer points
`spring.dubbo.global.config-file` at its own file; the starter builds one
`*client.Client` on that instance, and `consumer/main.go` only turns it into
the reference bean:

```go
gs.Provide(func(cli *client.Client) (greet.GreetService, error) {
    return greet.NewGreetService(cli,
        client.WithRequestTimeout(3*time.Second), client.WithRetries(2),
        client.WithCluster("failover"), client.WithLoadBalance("roundrobin"))
})
```

Because the client is built on the instance, it inherits the file's metrics
and tracing configuration; the reference options are the tuning this example
demonstrates.

## Run

Bring up the registry first:

```bash
docker compose up -d      # or docker-compose up -d
```

Terminal A — start the provider (long-lived, registers into etcd):

```bash
go run ./provider
```

Terminal B — start the consumer (discovers via etcd and calls):

```bash
go run ./consumer
```

Expected consumer output:

```
Response from discovered provider: Hello, Dubbo-Go!
```

Or run the one-shot smoke test (brings up etcd + provider, runs the consumer,
tears everything down):

```bash
bash scripts/smoke-test.sh
```

## Backend stacks

The app only ever speaks OTLP to `127.0.0.1:4317`, serves Prometheus on `:9090`
and writes JSON logs under `logs/`, so the backend pipeline is pluggable with
no code change. The top-level `docker-compose.yml` is the classic stack; three
alternatives live under `stacks/`, each a self-contained compose project:

| # | Stack | Pipeline | Metrics | Traces | Logs | Highlight |
|---|-------|----------|---------|--------|------|-----------|
| **1** | default (`docker-compose.yml`) | app → backend **directly** (no collector) | Prometheus (scrape) | Jaeger (OTLP) | Loki (Promtail) | The common starting point; each signal has its own backend |
| **2** | [`stacks/2-collector`](stacks/2-collector/) | app → **OTel Collector** → fan-out | Prometheus | Jaeger | Loki | Vendor-neutral single pipeline; instrumentation decoupled from the backends |
| **3** | [`stacks/3-lgtm`](stacks/3-lgtm/) | app → OTel Collector → **LGTM** | Prometheus (exemplars) | **Tempo** | Loki | **Correlation**: trace↔logs↔metric-exemplar jumps in Grafana |
| **5** | [`stacks/5-elastic`](stacks/5-elastic/) | app → OTel Collector → **Elasticsearch** | Elasticsearch | Elasticsearch | Elasticsearch | All three signals in one store, viewed in Kibana (OTel-native, no Beats) |

Run one stack instead of the default — the smoke script takes the stack name
and runs the same assertions against it:

```bash
docker compose -f stacks/3-lgtm/docker-compose.yml -p triple-demo-lgtm up -d   # manual
bash scripts/smoke-test.sh 3-lgtm                                              # one-shot
```

Stack 5 pulls the heaviest images and takes a minute to warm up (the smoke
script waits for Elasticsearch there). Numbering follows the survey done while
designing the set: a single ClickHouse store à la SigNoz/Uptrace and
VictoriaMetrics were deliberately left out.

### Where to look (per stack)

All UIs are on `127.0.0.1`; the service name everywhere is the app's
`triple-demo`.

- **2-collector** — Prometheus http://127.0.0.1:9099 (query
  `dubbo_provider_requests_total`); Jaeger http://127.0.0.1:16686 (service
  `triple-demo`); Grafana http://127.0.0.1:3000 → Explore → Loki →
  `{service_name="triple-demo"}` (the collector, not Promtail, ships the logs
  here).
- **3-lgtm** — Grafana http://127.0.0.1:3000 → Explore: a Tempo trace links to
  Loki (filtered by `trace_id`) and to Prometheus; a Prometheus panel with
  *Exemplars* enabled jumps from a dot to the Tempo trace; Loki
  `{service_name="triple-demo"} | json` exposes `trace_id` as a derived field
  into Tempo.
- **5-elastic** — Kibana http://127.0.0.1:5601 → *Discover* / *Observability*.
  All three signals land in Elasticsearch (`logs-triple-demo`,
  `traces-triple-demo`, `metrics-triple-demo`) through the collector's
  `elasticsearch` exporter.

## Observability

This example turns dubbo-go's **metrics and tracing on** as native
`dubbo.WithMetrics` / `dubbo.WithTracing` options on the instance the
provider and the consumer each build, and wires a
full local backend stack in `docker-compose.yml` so all three signals —
metrics, traces, logs — are visible end to end. Only the log file is
configuration.

| Signal  | Produced by                                    | Backend         | Where to look                                        |
| ------- | ---------------------------------------------- | --------------- | ---------------------------------------------------- |
| Metrics | dubbo-go Prometheus exporter, port `:9090`     | Prometheus      | UI http://127.0.0.1:9099 (query `up`, `dubbo_*`)     |
| Traces  | dubbo-go OTel → OTLP/gRPC `127.0.0.1:4317`     | Jaeger          | UI http://127.0.0.1:16686 (service `triple-demo`)    |
| Logs    | go-spring `log` → JSON files under `logs/`     | Loki (Promtail) | Loki HTTP API, port `:3100` (query below)            |

### Architecture & how it works

The provider and consumer run **on the host** (scripts/smoke-test.sh builds and runs them);
every backend runs **in a container** (docker-compose.yml). The host↔container
boundary is why each signal takes a slightly different path:

```
        HOST (provider + consumer)              DOCKER (docker-compose.yml)
  ┌────────────────────────────────┐        ┌──────────────────────────────┐
  │ provider                       │  reg/  │ etcd            :2379         │
  │   triple (HTTP/2)   :20000     │◀─disc─▶│   service registry            │
  │   /metrics (HTTP)   :9090      │        │                               │
  │   OTel SDK ─┐                  │        │ Prometheus      :9099 (UI)    │
  │   log file  │ ─┐               │        │ Jaeger    :4317 / :16686 (UI) │
  │ consumer    │  │               │        │ Loki            :3100         │
  │   /metrics  │  │    :9091      │        │ Promtail (tails /var/log/app) │
  │   OTel SDK ─┤  │               │        └──────────────────────────────┘
  │   log file  │  │               │
  └─────────────┼──┼───────────────┘
                │  │
   (1) METRICS — pull:   Prometheus ──GET /metrics every 5s──▶ provider :9090
                         (reaches the host via host.docker.internal)
   (2) TRACES  — push:   OTel SDK ──OTLP/gRPC spans──▶ Jaeger :4317 ─▶ :16686 UI
   (3) LOGS    — tail+push: process ─write▶ ../logs/*.log ◀─bind-mount─ Promtail
                         Promtail ──HTTP push──▶ Loki :3100 ─▶ query API
```

**(1) Metrics — a pull model.** dubbo-go's Prometheus registry
(`dubbo.WithMetrics(metrics.WithEnabled(), metrics.WithPrometheus(), ...)`) stands up
a plain HTTP endpoint that renders the current counter/gauge values on demand — it pushes nothing. The
provider serves it on `:9090`, the consumer on `:9091`. Prometheus is the active
party: on its `scrape_interval` (5s here) it issues `GET /metrics`, parses the
text-format response, and stores each sample with a timestamp. Because Prometheus
is in a container and the target is on the host, `docker/prometheus.yml`
targets `host.docker.internal:9090` (mapped via `extra_hosts` on Linux, native on
macOS/Windows). Metrics are registered lazily, so `dubbo_*` rows only appear
*after* the first RPC — that is why the smoke test calls before asserting.

**(2) Traces — a push model.** dubbo-go's OTel integration
(`dubbo.WithTracing(trace.WithEnabled(), ...)`) wraps each RPC in a span. An
in-process batch span processor buffers spans and exports them over **OTLP/gRPC** to the endpoint passed to
`dubbo.WithTracing` (`127.0.0.1:4317`), which is Jaeger's mapped collector port. Here the
*application* is the active party — it pushes to the collector; Jaeger stores the
spans and serves them at the `:16686` UI under service `triple-demo`.
`mode=always`/`ratio=1.0` samples every span, so even a single call shows up.

**(3) Logs — tail then push.** No log ever travels over the network from the
application. go-spring's `log` module (a `FileLogger` with a `JSONLayout`) writes
structured JSON lines to `../logs/<role>.log` on the host. That `logs/` directory
is **bind-mounted read-only** into the Promtail container at `/var/log/app`
(docker-compose.yml). Promtail (`docker/promtail-config.yml`) tails
`*.log`, tracks its read offset in a positions file, tags each line with
`job="triple-demo"` plus the source `filename`, and **pushes** batches to Loki's
`:3100` HTTP API. Loki indexes only the labels; the JSON body stays queryable via
the label selectors shown in the manual steps.

No application code talks to Prometheus, OTel, or Loki directly: metrics and
tracing are dubbo-go instance options (configured in the provider's `dubbogo.yaml`,
passed by the consumer's `NewConsumer`),

```go
dubbo.WithMetrics(metrics.WithEnabled(), metrics.WithPrometheus(), metrics.WithPrometheusExporterEnabled(),
    metrics.WithPort(9090), metrics.WithPath("/metrics")),
dubbo.WithTracing(trace.WithEnabled(), trace.WithOtlpGrpcExporter(), trace.WithEndpoint("127.0.0.1:4317"),
    trace.WithInsecure(), trace.WithW3cPropagator(), trace.WithAlwaysMode(), trace.WithRatio(1.0)),
```

and only the log file is a property:

```properties
# logging — structured JSON to logs/provider.log, collected by Promtail into Loki
logging.logger.root.type=FileLogger
logging.logger.root.layout.type=JSONLayout
logging.logger.root.dir=../logs
logging.logger.root.file=provider.log
```

**Two processes, two config files.** The provider and consumer read **separate**
`conf/app.properties` files (under `provider/` and `consumer/`), so the values
that would otherwise clash are simply set to different literals: the provider
serves metrics on `:9090` and logs to `provider.log`, the consumer serves
metrics on `:9091` and logs to `consumer.log`. Both write into the same
module-root `logs/` (via `../logs`) that Promtail tails. No env-var overrides are
needed — just run each process:

```bash
go run ./consumer
```

### Manual verification (step by step)

`scripts/smoke-test.sh` asserts only **endpoint liveness** (the provider serves `dubbo_*`
metrics, the RPC round-trips, no backend container crashed); it does **not** wait
for data to actually land in Prometheus/Jaeger/Loki. The steps below let you
confirm each signal by hand and see exactly what to expect at every stage. Run
them **while the stack is up** and **after at least one RPC has been made**.

> All `curl`/`open` targets are on `127.0.0.1`. If your shell has an HTTP proxy
> exported, add `127.0.0.1,localhost` to `no_proxy`/`NO_PROXY` first, otherwise
> the local requests get routed through the proxy and return nothing.

**Step 0 — bring everything up and make the calls.**

```bash
docker compose up -d          # or docker-compose up -d
go run ./provider &           # Terminal A: long-lived
go run ./consumer             # Terminal B: makes 21 Greet calls (1 + a batch of 20)
```

Expected: the consumer prints the canonical line, then a batch summary, then
exits.

```
Response from discovered provider: Hello, Dubbo-Go!
Sent 21 greetings (1 canonical + 20 batch)
```

**Step 1 — the provider exposes `dubbo_*` metrics.** Metrics are registered
lazily, so this only returns rows *after* the calls in step 0.

```bash
curl -s http://127.0.0.1:9090/metrics | grep '^dubbo_provider_requests_total{'
```

Expected — a counter for the `Greet` method at `21` (all calls from step 0):

```
dubbo_provider_requests_total{application_name="triple-demo",group="",interface="greet.GreetService",method="Greet",version="",...} 21
```

**Step 2 — Prometheus scraped the provider.** Query Prometheus's HTTP API (UI is
on `:9099`, its container port `9090` is remapped to avoid clashing with the
provider's `:9090`).

```bash
# a) the scrape target is healthy (value "1" = up)
curl -s -G 'http://127.0.0.1:9099/api/v1/query' \
  --data-urlencode 'query=up{job="triple-provider"}'

# b) the dubbo metric made it into Prometheus
curl -s -G 'http://127.0.0.1:9099/api/v1/query' \
  --data-urlencode 'query=dubbo_provider_requests_total'
```

Expected — `"status":"success"` and a result whose `"value"` ends in `"21"`
(the `up` query ends in `"1"`, i.e. healthy):

```json
{"status":"success","data":{"resultType":"vector","result":[{"metric":{"__name__":"up","job":"triple-provider","instance":"host.docker.internal:9090","role":"provider","service":"triple-demo"},"value":[...,"1"]}]}}
```

Or open the UI and query `up` / `dubbo_*`:

```bash
open http://127.0.0.1:9099
```

**Step 3 — the trace reached Jaeger.**

```bash
# a) the service registered
curl -s 'http://127.0.0.1:16686/api/services'

# b) several traces now exist, each with a "Greet" span
curl -s 'http://127.0.0.1:16686/api/traces?service=triple-demo&limit=30'
```

Expected — the service list contains `triple-demo`, and the traces payload
holds multiple traces (one per RPC), each containing a span whose
`operationName` is `Greet`:

```json
{"data":["triple-demo"],"total":1,"limit":0,"offset":0,"errors":null}
```

Or open the Jaeger UI, pick service `triple-demo`, and click *Find Traces*:

```bash
open http://127.0.0.1:16686
```

**Step 4 — the logs reached Loki (via Promtail).**

```bash
# a) Promtail is shipping both files
curl -s -G 'http://127.0.0.1:3100/loki/api/v1/label/filename/values'

# b) query the actual JSON log lines from the last hour
END=$(date +%s)000000000; START=$(($(date +%s)-3600))000000000
curl -s -G 'http://127.0.0.1:3100/loki/api/v1/query_range' \
  --data-urlencode 'query={job="triple-demo"}' \
  --data-urlencode "start=$START" --data-urlencode "end=$END" \
  --data-urlencode 'limit=5'
```

Expected — (a) lists both files, (b) returns `"status":"success"` with one or
more streams of JSON log lines:

```json
{"status":"success","data":["/var/log/app/consumer.log","/var/log/app/provider.log"]}
```

**Step 5 — the log files exist on disk.** Both processes write into the shared
module-root `logs/` (each via `../logs`); this is the directory Promtail
bind-mounts.

```bash
ls logs/
head -1 logs/provider.log
```

Expected — two files, and structured JSON lines:

```
consumer.log  provider.log
{"level":"info","time":"...","fileLine":"...","tag":"_app_def","msg":"ready",...}
```

**Step 6 — no backend crashed.**

```bash
docker compose ps        # or docker-compose ps
```

Expected — all five containers `Up`:

```
starter-dubbo-observability-stack-etcd         Up
starter-dubbo-observability-stack-jaeger       Up
starter-dubbo-observability-stack-loki         Up
starter-dubbo-observability-stack-prometheus   Up
starter-dubbo-observability-stack-promtail     Up
```
