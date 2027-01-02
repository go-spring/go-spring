# dubbo-go — REST (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [Dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/)
`GreetService` example that speaks the **REST** protocol — HTTP/1.1
transport with per-method (verb, path, param-source) routing served by
go-restful — wired the Go-Spring way via the reusable **starter-dubbo** library: `spring.dubbo.global.config-file` points at a native `dubbogo.yaml`
(application identity, registry, metrics and tracing are configured there), the
provider supplies a `Server` bean, and `smoke.Run()` drives the lifecycle of the
`gs.Server` bean created for the entry.

Unlike the Triple sibling in [`../observability-stack`](../observability-stack), REST has no
protobuf IDL and no code generator; unlike the classic-Dubbo
([`../classic-dubbo`](../classic-dubbo)) and JSON-RPC ([`../jsonrpc`](../jsonrpc)) siblings,
however, REST cannot be driven by method-reflection alone: dubbo-go needs a
`RestServiceConfig` map that pins every Go method to a concrete `(HTTP verb,
URL path, param source)` tuple before Serve is called. That map is
installed by `provider/handler.go` on the server side and by
`consumer/main.go` on the client side — both must agree, and both must be
in place before the process registers/dials.

It wires in an **etcd registry** for real **service registration &
discovery**: on startup the provider registers `com.example.GreetService`
(the Java-style dotted interface name) into etcd; the consumer never learns
the provider's host:port and instead resolves a live address from the same
etcd.

This is a runnable example, **not** a reusable starter module.

## Verification

Provider and consumer pin the same verb/path map in `RestServiceConfig`; the
consumer discovers the provider through etcd and calls it once. The smoke test
brings up etcd only and asserts the REST round-trip, that `/metrics` serves
dubbo metrics, that a log file is written under `logs/`, and that trace spans
are exported to the provider's stdout.

## Topology

```
                ┌──────────────┐
   register     │     etcd     │   discover
  ┌────────────▶│  :2379       │◀────────────┐
  │             └──────────────┘             │
  │ com.example.GreetService                 │ resolve provider addr
  │ → rest://<host>:20003                    │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀──── REST (HTTP/1) ────│  consumer  │
│ smoke.Run │  GET /greet?name=...   │ one-shot   │
│ :20003     │──────────────────────▶│ assert+exit│
└────────────┘   echo name (JSON)     └────────────┘
```

## Layout

```
starter/starter-dubbo/examples/rest/
├── idl/greet.go             # the "IDL": interface name, method name, HTTP verb+path+query constants
├── idl/gen.sh               # no-op — REST has no IDL codegen
├── provider/handler.go      # GreetProvider (Go struct) + RestServiceConfig
├── provider/main.go         # Server bean (service registration) + smoke.Run(); long-lived, registers into etcd
├── consumer/main.go         # RestServiceConfig registration + gs-wired consumer: starter's client + one reference bean
├── provider/conf/app.properties  # provider config (server entry, log file, native config file pointer)
├── provider/conf/dubbogo.yaml    # application name + etcd registry + metrics/tracing
├── consumer/conf/app.properties  # consumer config (native config file pointer)
├── consumer/conf/dubbogo.yaml    # application name + etcd registry + consumer protocol/metrics/tracing
├── docker-compose.yml       # local etcd
└── scripts/smoke-test.sh    # smoke test: bring up etcd+provider, run consumer, tear down
```

## How it was generated

Nothing was generated. REST has no protobuf/thrift IDL and no code generator
in dubbo-go v3 — the service surface is a hand-written Go file
(`idl/greet.go`) that pins the Java-style interface name, method name, and
the HTTP verb / path / query-key constants, plus a hand-written provider
struct with the matching method signature and hand-written
`RestServiceConfig` maps on both sides. Running `./idl/gen.sh` prints a one-line
"nothing to do" for symmetry with the Triple sibling.

## Choosing this protocol vs. the siblings

| Concern              | Triple (`../observability-stack`)                | Dubbo/Hessian2 (`../classic-dubbo`)               | JSON-RPC (`../jsonrpc`)                                 | REST (this module)                                      |
| -------------------- | ----------------------------------- | ----------------------------------------- | ------------------------------------------------------- | ------------------------------------------------------- |
| Transport            | HTTP/2                              | Raw TCP                                   | HTTP/1.1                                                | HTTP/1.1                                                |
| Payload              | protobuf                            | Hessian2                                  | JSON-RPC 2.0 envelope                                   | Plain JSON, no envelope                                 |
| URL layout           | fixed by protocol                   | fixed by protocol                         | fixed by protocol (`POST /<interface>`)                 | user-defined per method (verb + path + param source)    |
| IDL                  | `.proto` + `protoc-gen-go-triple`   | none — hand-written Go structs            | none — hand-written Go structs                          | none — Go structs + hand-written RestServiceConfig maps |
| Client-side wiring   | Typed stub                          | Interface name only                       | Interface name only                                     | Interface name + method-mapping map                     |
| Cross-language reach | Any gRPC/Triple client              | Java Dubbo (native), Hessian2 runtimes    | Anything speaking HTTP + JSON                           | Anything speaking HTTP (curl, browsers, gateways, ...)  |
| When to pick         | Greenfield Go microservices         | Interop with existing Java Dubbo services | Bare-HTTP clients / lowest common denominator           | REST-style public APIs, gateway-friendly endpoints      |

## Configuration

```properties

# The dubbo server only starts when its address is configured.
spring.dubbo.server.api.addr=127.0.0.1:20003
spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.protocol=rest
```

Everything else is a dubbo-go native block in each side's `conf/dubbogo.yaml`:
the etcd registry, metrics / tracing, and `consumer.protocol: rest`. The
consumer points `spring.dubbo.global.config-file` at its own file; the starter
builds one `*client.Client` on that instance, and `consumer/main.go` only turns
it into the reference bean:

```go
gs.Provide(func(cli *client.Client) (*GreetService, error) {
    return NewGreetService(cli, client.WithRequestTimeout(3*time.Second))
})
```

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
own `metrics:` and `otel:` blocks in their `dubbogo.yaml`; the log file comes from
go-spring `log` properties in the provider's `conf/app.properties` (the consumer
has no file logger and logs to the console).

| Signal  | Produced by                                                          | Where to look                                                    |
| ------- | -------------------------------------------------------------------- | ---------------------------------------------------------------- |
| Metrics | dubbo-go Prometheus exporter, provider `:9090`, consumer `:9091`     | `curl http://127.0.0.1:9090/metrics` (query `dubbo_*`)           |
| Traces  | dubbo-go OTel, exported to stdout                                    | provider stdout (the `"Name": "Greet"` span)                     |
| Logs    | go-spring `log` → `logs/provider.log`                                | structured JSON lines under the local `logs/` directory          |

### Configuration and how it works

The matching blocks in the provider and consumer `conf/dubbogo.yaml` look like
this (the consumer uses `port: "9091"` and declares `protocol: rest` under
`consumer:`):

```yaml
dubbo:
  application:
    name: rest-demo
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
flushes periodically, so about 5 seconds after the call the provider writes its
server span named `"Name": "Greet"` to terminal A's stdout. The smoke script
sleeps 6 seconds after the consumer ends and then greps the provider's stdout for
the span.

**(3) Logs — local JSON files.** go-spring's `log` module (a `FileLogger` with a
`JSONLayout`) writes structured JSON lines to `../logs/provider.log`:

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
module-root `logs/`). The provider serves metrics on `:9090` and logs to
`provider.log`; the consumer serves metrics on `:9091` and traces to stdout as
well, but configures no file logger and logs to the console only. No env-var
overrides are needed.

### Manual verification (step by step)

`scripts/smoke-test.sh` covers the full path: wait for etcd healthy, start the
provider, assert `/metrics` serves `dubbo_*`, run the consumer and assert the
echoed value, sleep 6 seconds, then assert a log file exists under `logs/` and
the provider stdout holds a `Greet` span. The steps below let you confirm each
signal by hand. Run them **after at least one RPC has been made**; all `curl`
targets are on `127.0.0.1`, so if your shell has an HTTP proxy exported, add
`127.0.0.1,localhost` to `no_proxy`/`NO_PROXY` first.

**Step 0 — bring up etcd and make the call.** Keep terminal A in the foreground:
spans are written to its stdout.

```bash
docker compose up -d          # or docker-compose up -d
go run ./provider             # Terminal A: long-lived; its stdout carries provider spans
```

Terminal B:

```bash
go run ./consumer             # makes one Greet call and exits
```

Expected:

```
Response from discovered provider: Hello, Dubbo-Go!
```

**Step 1 — the provider exposes `dubbo_*` metrics.** Metrics are registered
lazily, so this only returns rows *after* the call in step 0.

```bash
curl -s http://127.0.0.1:9090/metrics | grep '^dubbo_provider_requests_total{'
```

Expected — a counter for the `Greet` method at `1` (the single call from step 0):

```
dubbo_provider_requests_total{application_name="rest-demo",group="",interface="com.example.GreetService",method="Greet",version="",...} 1
```

**Step 2 — spans are on stdout.** Wait for the batch exporter to flush (about 5
seconds), then look for the provider span in terminal A's output. It carries
`"Name": "Greet"`, `rpc.system=apache_dubbo`, and
`rpc.service=com.example.GreetService`. When running the smoke script instead,
the captured provider stdout is what holds the span.

**Step 3 — the log file exists on disk.**

```bash
ls logs/
head -1 logs/provider.log
```

Expected — one file (`provider.log`; the consumer has no file logger and logs to
the console) and structured JSON lines:

```
provider.log
{"level":"info","time":"...","fileLine":"...","tag":"_app_def","msg":"ready",...}
```

**Step 4 — the backend container is healthy.**

```bash
docker compose ps        # or docker-compose ps
```

Expected — one container, etcd, `Up`:

```
starter-dubbo-rest-etcd         Up
```

To send spans to a real backend (Jaeger, an OTLP collector, ...), change
`otel.tracing.exporter` and configure its endpoint in `conf/dubbogo.yaml`; this
example deliberately keeps only the core configuration. Real backend stacks live
in [starter-otel/examples/observability-stack](../../../starter-otel/examples/observability-stack/).
