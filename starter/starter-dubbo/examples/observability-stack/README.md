# dubbo-go — Triple (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [Dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/) `GreetService`
example generated from a **protobuf** IDL via `protoc-gen-go-triple`, then
wired the Go-Spring way via the reusable **starter-dubbo** library: the
provider supplies a `Server` bean, `spring.dubbo.global.config-file` points at
a native `dubbogo.yaml` (application identity, etcd registry, metrics and
tracing are all configured there), and `smoke.Run()` drives the lifecycle of the
`gs.Server` bean created for the entry. `docker-compose.yml` brings up etcd
only; metrics are served locally by dubbo-go's Prometheus exporter, traces go to
the stdout exporter, and logs are written to JSON files under `logs/`.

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

The smoke test brings up etcd only, starts the provider and the consumer, and
asserts the Triple round-trip over etcd discovery, that `/metrics` serves dubbo
metrics and the Greet request counter grows with the batch calls, that log files
are written under `logs/`, and that trace spans are exported to the provider's
stdout.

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
│ smoke.Run │      Greet(name)       │ one-shot   │
│ :20000     │──────────────────────▶│ assert+exit│
└────────────┘       echo name        └────────────┘
```

## Layout

```
starter/starter-dubbo/examples/observability-stack/
├── idl/
│   ├── greet.proto             # Protobuf IDL
│   ├── gen.sh                  # regenerates idl/proto/*.go from the IDL
│   └── proto/
│       ├── greet.pb.go             # protoc-generated messages (DO NOT EDIT)
│       └── greet.triple.go         # Triple-generated stubs (DO NOT EDIT)
├── provider/handler.go      # GreetProvider
├── provider/main.go         # Server bean (service registration) + smoke.Run(); long-lived, registers into etcd
├── provider/conf/app.properties  # provider config (server entry, log file, native config file pointer)
├── consumer/main.go         # gs-wired consumer: the starter's *client.Client + one reference bean; asserts and exits
├── consumer/conf/app.properties  # consumer config (log file + native config file pointer)
├── consumer/conf/dubbogo.yaml    # application name + etcd registry + consumer metrics/tracing
├── docker-compose.yml       # local etcd
└── scripts/smoke-test.sh    # smoke test: bring up etcd+provider, run consumer, tear down
```

## How it was generated

```bash
# tools (once)
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install github.com/dubbogo/protoc-gen-go-triple/v3@latest

# generate messages + Triple stubs from the IDL (or just run ./idl/gen.sh)
protoc --proto_path=idl \
  --go_out=paths=source_relative:./idl \
  --go-triple_out=paths=source_relative:./idl \
  idl/greet.proto
```

The generator produces `greet.pb.go` and `greet.triple.go` in `idl/`, which
is shared by both the provider and the consumer. Re-running `./idl/gen.sh`
regenerates only those files without touching the refactored business code.

> Note: on a go1.26 toolchain whose `runtime.Version()` carries an experiment
> suffix (e.g. `go1.26.1-X:jsonv2`), `protoc-gen-go-triple` v3.0.3 panics while
> parsing the version. Rebuild it from source with the version string
> truncated to its numeric part.

## The refactor: native Dubbo-go → Go-Spring + registry

| Concern         | Dubbo-go scaffold                          | Go-Spring version                                                              |
| --------------- | ------------------------------------------ | ------------------------------------------------------------------------------ |
| Startup         | `srv.Serve()` blocks in `main()`           | starter registers one `gs.Server` bean per instance; `smoke.Run()` drives Run/Stop |
| Handler wiring  | `RegisterGreetServiceHandler(svr, &impl)`  | the application's `Server` bean, which registers the service |
| Server enable   | always on                                  | one `gs.Server` bean per `spring.dubbo.server.<name>` entry (`addr`, `protocol`)   |
| Port            | hard-coded default                         | `${spring.dubbo.server.api.addr}` from `conf/app.properties`                |
| Registration    | none (direct)                              | `registries:` in conf/dubbogo.yaml → etcd                                               |
| Discovery       | consumer `WithClientURL("host:port")`      | starter's `*client.Client` + one reference bean, resolves by interface name from etcd |
| Shutdown        | process-owned                              | Go-Spring coordinates exit (SIGTERM → `Stop()` lets `Run` return); the starter turns dubbo-go's internal signal handler off, so its deregister/drain does not run — see the starter README |

The `gs.Server` adapter lives in the reusable **starter-dubbo** module, which is
the crux: Dubbo-go's `Serve()` binds the listener, registers the provider into
etcd, and then blocks forever, so the starter runs it in a goroutine started
only after `sig.TriggerAndWait()`, while `Run` parks on a done channel that
`Stop()` closes to hand control back to Go-Spring's shutdown.

Each side configures `registries:` (the etcd address) in its own
`conf/dubbogo.yaml`; the consumer never supplies a provider address: the
interface name `greet.GreetService` is baked into the Triple-generated stub, and
Dubbo uses it to find a live provider in etcd and call it. Because Triple ships
a code-generated stub, the consumer builds one from the starter's
`*client.Client` (`greet.NewGreetService(cli)`) and calls `svc.Greet(ctx, req)`
directly — no reflective `conn.CallUnary` like the Hessian2 sibling.
## Choosing a registry

This example standardizes on **etcd** for easy cross-comparison with the other
examples in this collection. Dubbo-go natively supports **Nacos**, **ZooKeeper**, and
**Polaris** as well: swap the `registries:` block in
`provider/conf/dubbogo.yaml` and `consumer/conf/dubbogo.yaml` for the matching
`protocol` (such as `nacos`, `zookeeper`, `polaris`) and `address` (the
`../discovery-*` examples show each one). With Nacos you can also inspect the
registered services directly in its built-in `:8848/nacos` console.
## Configuration

The provider and consumer each own a `conf/app.properties` under their own
directory (`provider/conf/`, `consumer/conf/`); `smoke.Run` chdirs into the
directory of the file that calls it, so each process loads its own file. The two share the
same registry, application name, and tracing setup, but differ where they must
not collide — the metrics port and log file — so no runtime env-var overrides
are needed. The snippet below is drawn from the provider's file.

```properties

# The dubbo server only starts when its address is configured.
spring.dubbo.server.api.addr=127.0.0.1:20000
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

## Observability

This example turns dubbo-go's **metrics and tracing on** through the native
`conf/dubbogo.yaml` only, with no external observability backend:
`docker-compose.yml` holds etcd alone. The provider and the consumer each set their
own `metrics:` and `otel:` blocks in their `dubbogo.yaml`; the log files come from
go-spring `log` properties in `conf/app.properties`.

| Signal  | Produced by                                                          | Where to look                                                    |
| ------- | -------------------------------------------------------------------- | ---------------------------------------------------------------- |
| Metrics | dubbo-go Prometheus exporter, provider `:9090`, consumer `:9091`     | `curl http://127.0.0.1:9090/metrics` (query `dubbo_*`)           |
| Traces  | dubbo-go OTel, exported to stdout                                    | provider / consumer stdout (the `"Name": "Greet"` span)          |
| Logs    | go-spring `log` → `logs/provider.log`, `logs/consumer.log`            | structured JSON lines under the local `logs/` directory          |

### Configuration and how it works

The matching blocks in the provider and consumer `conf/dubbogo.yaml` look like
this (the consumer uses `port: "9091"`):

```yaml
dubbo:
  application:
    name: triple-demo
  registries:
    etcdv3:
      protocol: etcdv3
      address: 127.0.0.1:2379
  metrics:
    enable: true
    protocol: prometheus
    port: "9090"
    path: /metrics
    prometheus:
      exporter:
        enabled: true
  otel:
    tracing:
      enable: true
      exporter: stdout
      propagator: w3c
      sample-mode: always
```

**(1) Metrics — an HTTP endpoint served by the app.** `metrics:` turns on dubbo-go's
built-in Prometheus exporter: the provider serves `/metrics` on `:9090`, the
consumer on `:9091`, rendering current counter/gauge values on demand; no
external Prometheus scrape is involved. Metrics are registered lazily, so
`dubbo_*` rows only appear *after* the first RPC — that is why the smoke test
calls before asserting. No application code touches metrics: dubbo-go appends the
metrics filter to the provider and consumer filter chains from the config.

**(2) Traces — written to stdout.** `otel.tracing.exporter: stdout` writes each
RPC's spans as JSON on process stdout; `sample-mode: always` samples every span
and `propagator: w3c` propagates context. The in-process batch span processor
flushes periodically, so about 5 seconds after the calls, terminal A (provider)
shows its server span named `"Name": "Greet"`. The smoke script sleeps 6 seconds
after the consumer ends and then greps the provider's stdout for the span.

**(3) Logs — local JSON files.** go-spring's `log` module (a `FileLogger` with a
`JSONLayout`) writes structured JSON lines to `../logs/<role>.log`:

```properties
# logging — structured JSON to logs/provider.log
logging.logger.root.type=FileLogger
logging.logger.root.layout.type=JSONLayout
logging.logger.root.dir=../logs
logging.logger.root.file=provider.log
```

**Two processes, two config files.** The provider and consumer read **separate**
`conf/app.properties` files (under `provider/` and `consumer/`; `smoke.Run`
chdirs into the directory of the file that calls it, so `../logs` resolves to the
module-root `logs/`). Both write into the same module-root `logs/`: the provider
serves metrics on `:9090` and logs to `provider.log`; the consumer serves metrics
on `:9091` and logs to `consumer.log`, with one `greet ok` INFO line per batch
call from `consumer/main.go`. No env-var overrides are needed.

### Manual verification (step by step)

`scripts/smoke-test.sh` covers the full path: wait for etcd healthy, start the
provider, assert `/metrics` serves `dubbo_*`, run the consumer and assert the
echoed value, assert the Greet counter is >= 10, sleep 6 seconds, then assert a
log file exists under `logs/` and the provider stdout holds a `Greet` span. The
steps below let you confirm each signal by hand. Run them **after at least one
RPC has been made**; all `curl` targets are on `127.0.0.1`, so if your shell has
an HTTP proxy exported, add `127.0.0.1,localhost` to `no_proxy`/`NO_PROXY` first.

**Step 0 — bring up etcd and make the calls.** Keep terminal A in the foreground:
spans are written to its stdout.

```bash
docker compose up -d          # or docker-compose up -d
go run ./provider             # Terminal A: long-lived; its stdout carries provider spans
```

Terminal B:

```bash
go run ./consumer             # makes 21 Greet calls (1 canonical + 20 batch)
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

**Step 2 — spans are on stdout.** Wait for the batch exporter to flush (about 5
seconds), then look for the provider span in terminal A's output (the consumer is
a one-shot process, so its client span is not guaranteed to flush before exit).
Each span carries `"Name": "Greet"`,
`rpc.system=apache_dubbo`, and `rpc.service=greet.GreetService`. When running
the smoke script instead, the captured provider stdout is what holds the span.

**Step 3 — the log files exist on disk.**

```bash
ls logs/
head -1 logs/provider.log
grep '"msg":"greet ok"' logs/consumer.log | head -1
```

Expected — two files (`consumer.log  provider.log`) and structured JSON lines;
`consumer.log` holds 20 `greet ok` entries:

```
consumer.log  provider.log
{"level":"info","time":"...","fileLine":"...","tag":"_app_def","msg":"ready",...}
{"level":"info","time":"...","fileLine":"...","tag":"_app_def","msg":"greet ok","i":1,"body":"Dubbo-Go caller #1"}
```

**Step 4 — the backend container is healthy.**

```bash
docker compose ps        # or docker-compose ps
```

Expected — one container, etcd, `Up`:

```
starter-dubbo-observability-stack-etcd         Up
```

To send spans to a real backend (Jaeger, an OTLP collector, ...), change
`otel.tracing.exporter` and configure its endpoint in `conf/dubbogo.yaml`; this
example deliberately keeps only the core configuration. Real backend stacks live
in [starter-otel/examples/observability-stack](../../../starter-otel/examples/observability-stack/).
