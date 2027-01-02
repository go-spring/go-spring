# dubbo-go — JSON-RPC (Go-Spring style)

[English](README.md) | [中文](README_CN.md)

A [Dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/)
`GreetService` example that speaks the **JSON-RPC 2.0** protocol — HTTP/1.1
transport with a **JSON** body — wired the Go-Spring way via the reusable **starter-dubbo** library: `spring.dubbo.global.config-file` points at a native `dubbogo.yaml`
(application identity, registry, metrics and tracing are configured there), the
provider supplies a `Server` bean, and `smoke.Run()` drives the lifecycle of the
`gs.Server` bean created for the entry.

Unlike the Triple sibling in [`../observability-stack`](../observability-stack), this protocol has no
protobuf IDL and no code generator in dubbo-go v3: services are plain Go
structs whose exported method signatures are reflected over at registration
time and marshalled with `encoding/json` on the wire. That makes JSON-RPC
the interop path of last resort — anything that can speak HTTP and JSON
(curl, browsers, non-Go languages without a Dubbo SDK) can hit the provider
directly without a client library.

It wires in an **etcd registry** for real **service registration &
discovery**: on startup the provider registers `com.example.GreetService`
(the Java-style dotted interface name) into etcd; the consumer never learns
the provider's host:port and instead resolves a live address from the same
etcd.

This is a runnable example, **not** a reusable starter module.

## Verification

The smoke test brings up etcd only and asserts the JSON-RPC round-trip over etcd
discovery, that `/metrics` serves dubbo metrics and the Greet request counter
grows with the batch calls, that log files are written under `logs/`, and that
trace spans are exported to the provider's stdout. The script runs with
`GOEXPERIMENT=nojsonv2` to avoid an upstream JSON codec bug.

## Topology

```
                ┌──────────────┐
   register     │     etcd     │   discover
  ┌────────────▶│  :2379       │◀────────────┐
  │             └──────────────┘             │
  │ com.example.GreetService                 │ resolve provider addr
  │ → jsonrpc://<host>:20002                 │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀── JSON-RPC (HTTP/1) ──│  consumer  │
│ smoke.Run │      Greet(name)       │ one-shot   │
│ :20002     │──────────────────────▶│ assert+exit│
└────────────┘       echo name        └────────────┘
```

## Layout

```
starter/starter-dubbo/examples/jsonrpc/
├── idl/greet.go             # the "IDL": interface name + method-name constants
├── idl/gen.sh               # no-op — JSON-RPC has no IDL codegen
├── provider/handler.go      # GreetProvider
├── provider/main.go         # Server bean (service registration) + smoke.Run(); long-lived, registers into etcd
├── provider/conf/app.properties  # provider config (server entry, log file, native config file pointer)
├── consumer/main.go         # gs-wired consumer: the starter's *client.Client + one reference bean; asserts and exits
├── consumer/conf/app.properties  # consumer config (log file + native config file pointer)
├── consumer/conf/dubbogo.yaml    # application name + etcd registry + consumer protocol/metrics/tracing
├── docker-compose.yml       # local etcd
└── scripts/smoke-test.sh    # smoke test: bring up etcd+provider, run consumer, tear down
```

## How it was generated

Nothing was generated. JSON-RPC has no protobuf/thrift IDL and no code
generator in dubbo-go v3 — the service surface is a hand-written Go file
(`idl/greet.go`) that pins the Java-style interface name and method
names, plus a hand-written provider struct with the matching method
signature. Running `./idl/gen.sh` prints a one-line "nothing to do" for
symmetry with the Triple sibling.

Any JSON-serializable Go type can be used as a parameter or return; there
is no equivalent to Hessian2's POJO registration table.

## Choosing this protocol vs. Triple / classic-Dubbo

| Concern              | Triple (`../observability-stack`)                | Dubbo/Hessian2 (`../classic-dubbo`)               | JSON-RPC (this module)                                  |
| -------------------- | ----------------------------------- | ----------------------------------------- | ------------------------------------------------------- |
| Transport            | HTTP/2                              | Raw TCP                                   | HTTP/1.1                                                |
| Payload              | protobuf                            | Hessian2                                  | JSON                                                    |
| IDL                  | `.proto` + `protoc-gen-go-triple`   | none — hand-written Go structs            | none — hand-written Go structs                          |
| Cross-language reach | Any gRPC/Triple client              | Java Dubbo (native), Hessian2 runtimes    | Anything speaking HTTP + JSON (curl, browsers, ...)     |
| Client call style    | Typed stub (`svc.Greet(ctx, req)`)  | Reflective (`conn.CallUnary(...)`)        | Reflective (`conn.CallUnary(...)`)                      |
| When to pick         | Greenfield Go microservices         | Interop with existing Java Dubbo services | Debugging / bare-HTTP clients / lowest common denominator |

## Configuration

The provider and consumer each own a `conf/app.properties` under their own
directory (`provider/conf/`, `consumer/conf/`); `smoke.Run` chdirs into the
directory of the file that calls it, so each process loads its own file. The two share the
same registry, application name, and tracing setup, but differ where they must
not collide — the metrics port and log file — so no runtime env-var overrides
are needed. The snippet below is drawn from the provider's file.

```properties

# The dubbo server only starts when its address is configured.
spring.dubbo.server.api.addr=127.0.0.1:20002
spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.protocol=jsonrpc
```

Everything else is a dubbo-go native block in each side's `conf/dubbogo.yaml`:
the etcd registry and the metrics / tracing settings. The consumer points
`spring.dubbo.global.config-file` at its own file; the starter builds one
`*client.Client` on that instance, and `consumer/main.go` only turns it into
the reference bean:

```go
gs.Provide(func(cli *client.Client) (*GreetService, error) {
    return NewGreetService(cli, client.WithRequestTimeout(3*time.Second), client.WithRetries(2))
})
```

`consumer.protocol: jsonrpc` in the file is what makes the reference speak
JSON-RPC; the options are the reference tuning this example demonstrates.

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
this (the consumer uses `port: "9091"` and declares `protocol: jsonrpc` under
`consumer:`):

```yaml
dubbo:
  application:
    name: jsonrpc-demo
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
dubbo_provider_requests_total{application_name="jsonrpc-demo",group="",interface="com.example.GreetService",method="Greet",version="",...} 21
```

**Step 2 — spans are on stdout.** Wait for the batch exporter to flush (about 5
seconds), then look for the provider span in terminal A's output (the consumer is
a one-shot process, so its client span is not guaranteed to flush before exit).
Each span carries `"Name": "Greet"`,
`rpc.system=apache_dubbo`, and `rpc.service=com.example.GreetService`. When
running the smoke script instead, the captured provider stdout is what holds the
span.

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
starter-dubbo-jsonrpc-etcd         Up
```

To send spans to a real backend (Jaeger, an OTLP collector, ...), change
`otel.tracing.exporter` and configure its endpoint in `conf/dubbogo.yaml`; this
example deliberately keeps only the core configuration. Real backend stacks live
in [starter-otel/examples/observability-stack](../../../starter-otel/examples/observability-stack/).

## Known upstream issue: Go 1.26 (`jsonv2` experiment) x dubbo-go v3.3.1

Under a Go toolchain built with the `jsonv2` experiment enabled
(`runtime.Version()` carries an `-X:jsonv2` suffix, the default on Go 1.26),
`dubbo.apache.org/dubbo-go/v3/protocol/jsonrpc.(*serverRequest).UnmarshalJSON`
recurses indefinitely: it calls `encoding/json.Unmarshal` on its own receiver
type, and the v2 arshaler treats the method as an override and dispatches
back into `UnmarshalJSON`, exploding the goroutine stack. The provider
process crashes on the first request, so the next consumer dial to the same
port fails with `connect: connection refused`.

The example code itself is correct — this is an upstream defect in dubbo-go
v3.3.1's JSONRPC protocol implementation. Options:

- Run this example on a Go toolchain **without** the `jsonv2` experiment
  (`GOEXPERIMENT=nojsonv2` at Go-build time, or a Go 1.25 toolchain).
- Wait for a dubbo-go release that stops calling `json.Unmarshal` on the
  method receiver from inside its own `UnmarshalJSON`.

`go build ./...` / `go vet ./...` succeed on any toolchain; `scripts/smoke-test.sh` will
fail until the upstream fix is in place.
