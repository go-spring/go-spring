# Open Defects and Known Failures

[English](KNOWN_ISSUES.md) | [中文](KNOWN_ISSUES_CN.md)

This file is a **maintainer-facing** list, and it only collects **unresolved problems**: defects that have not been located, known failures, and to-dos that are blocked. Pure facts do not go into this file, whether they describe how a mechanism works, give version parameters, or record a design decision that has already been made. Those are conventions or common knowledge, and each one belongs in the docs of its own module. Project progress and the decisions still open are in [STATUS_CN.md](STATUS.md), and the proposals already closed are in [ARCHITECTURE_CN.md](ARCHITECTURE.md) §4.1.

Logged on 2026-10-06. **Every judgement in this file carries a date, so check it against the current code before you use it.** Several batches of notes from the same period have already turned out to be out of step with the code.

---

## 1. Open Defects

### 1.1 `starter-http/client` fails 100% of requests to a direct backend once resilience is on (not located)

Found on 2026-08-12, during the end-to-end check of wiring fault injection into http-client. **The root cause has still not been located.**

**Symptom**: with resilience on, 100% of requests to a direct backend fail and the breaker opens right away. With resilience off, which means the plain transport, there are 0 errors.

**Reproduce**: in `starter-http/client/examples/load/go.mod`, set `spring.http-client.load.resilience.enabled=true` in the conf, with any error-threshold, max-retries, or timeout, and point it at the embedded backend `127.0.0.1:18080`. A direct curl to that address returns 200 as normal.

**Assessment at the time**: the fault wiring did not introduce this, because the path is the same when fault is off. The suspicion fell on the interaction between the resilience RoundTripper and the declarative http-client transport, which is `fixedHostTransport` → `otelhttp` → `DefaultTransport`. The likely fault is that a successful 200 is counted as a failure, or that the retries make the backend refuse connections, so the breaker opens right away. What this affects is the usability of resilience in http-client as a whole, not only fault.

**Where to look next**: compare the breaker's success/failure counts with and without the http-client transport wrapped in. Those counts come from the RoundTripper's return value plus the 5xx check.

**⚠ Current state to be re-confirmed (2026-10-06)**: the old `cloud/governance/dataplane/outbound/resilience/roundtripper.go` **no longer exists**. The mechanism has since moved to `NewRoundTripper(base, exec, service, prop, nil)` in `cloud/governance/dataplane/outbound/resilience/adapter_http.go`, which gateway and others use now. **Whether this defect is still present can only be decided by actually running `example-load`**. It was not run during this round of cleanup.

### 1.2 Failure paths log twice: once deep in the stack, then once more at the outermost layer (known, accepted for now) (2026-12-25)

**Current state**: on the startup and refresh failure paths, a starter first writes one `log.Error` at a deeper layer and then does `return err`. Once the error reaches the outermost boundary, the central logging writes it again. `gs.startApp` in `spring/gs/app.go` logs startup errors, and `obsconf.Refresh` in `cloud/observability/conf/conf.go` logs property refresh errors. The same error can therefore be printed twice. The scope is the roughly 19 places where a Server bean fails to construct (F-R05-2) and the roughly 29 places in the config starter's `Load` failure branch (F-R21-4).
 One layer down there is the same shape: a messaging `common` package's `Options` logs a TLS build failure, and its `Dial` logs the error it gets back (nats, kafka, rabbitmq and mqtt). The discovery entries R06-1 and R19-10 were closed into this one on 2026-12-30. Fixing any single site is easy; what is missing is a rule that says which layer logs, so nothing is removed until that rule is set.

**Current decision (2026-12-25)**: accept the current state for now. The first, deeper log entry is not required to sit exactly where the error was produced. When the outermost layer logs again and that produces a duplicate, treat the duplicate as normal and do not clean it up as a defect. The reason is a trade-off. On one side, we want the error log to be written once, at the final failure. On the other side, the deeper log carries the source location and the context fields, since the error abstraction can only carry text right now and there is no structured channel for error fields. There is also the worry that "a `return err` cannot assume the outer layer will handle or log it". No lighter mechanism can replace this yet, so until the mechanism is settled, do not force it down to one layer.

**Trigger** (for reopening the discussion later): when the cases where the central log needs to carry source or context fields grow in number, or when the duplicate logs become real noise for troubleshooting or alerting, or when a structured context carrier that travels with the error is introduced, then close this out in one place. One way is to fold the deeper context into `errutil.Explain` and delete the deeper `log.Error`.

---

## 2. Known Failures and Blocked Items

### Known failures (not regressions, logged 2026-12-18)

- `TestPicker_RotatesAndEvictsFailingInstance` in `starter-grpc/client`.
- The observability example smoke tests for gin and echo.
- `scripts/versions.sh check`: the gate is stale and was set aside on 2026-12-30, to be picked up again later. It reports version drift everywhere (1495 places on 2026-12-30, up from 1151 across 290 modules on 2026-12-25; for example otel 1.45.0 is above the 1.43.0 baseline), so its result says nothing about the change under verification. Do not run it for verification and do not report what it prints. `check-all.sh` still lists it, so that one line shows red there; read past it.
- The observability gate `scripts/check-observability.sh` is not in `check-all.sh`. See the observability gate section below.
- `scripts/gofmt-all.sh --check` reports 9 files (seen 2026-12-30): the generated `greet.pb.go` and `greet.triple.go` under `starter/starter-dubbo/examples/{discovery-etcd,discovery-nacos,discovery-polaris,observability-stack}/idl/proto`, and `gs/gs-http-gen/lib/pathidl/parser_test.go`. The generated files are fixed by rerunning their generator, not by hand.
- `scripts/check-driver-name.sh` reports the five gorm drivers (seen 2026-12-30): the `driver.go` of `starter-gorm-clickhouse`, `-mysql`, `-postgresql`, `-sqlite` and `-sqlserver` takes `name`, and its interface comment lacks the OPAQUE contract.
- `scripts/check-build-all.sh` reports `log/benchmarks/fields` with `go: no main packages to build` (seen 2026-12-30). The module holds benchmarks only, and the script builds main packages.

Do not run these items, and do not report them as new problems. Before you call any one of them a new problem, first compare it against the baseline commit.

---


### HTTP/RPC families are not wired into inbound governance (F-R31-1, F-R05-3, deferred 2026-12-27)

On 12-08 (`9a2d45f12`) the inbound adapters for gin and echo were removed and nothing replaced them, so the inbound rules for rate limiting, isolation, and fault injection have no effect on HTTP/RPC services. Right now only six message consumers use `Inbound.Run`, and they are kafka, mqtt, nats, pulsar, rabbitmq, and rocketmq. The split `Before`/`After` shape in `cloud/governance/dataplane/inbound/inbound.go`, `render.go`, the missing HTTP op constructor in `observe`, and `starter/starter-http/server/server_policy.go` (zero call sites since 12-08) are all still there. The matching `admission/README.md` has been changed to tell it straight: only message consumers drive admission, and no HTTP/RPC starter is wired in.

- **Current decision (2026-12-27)**: do not build this for now. Keep what is there and delete nothing, and come back to wire the adapters once the inbound design is settled.
- **The minimal shape when this is built**: change the `fn` of `Inbound.Run` to `func(ctx, *Observation) error`, and then the split `Before`/`After` shape can go. Add `HTTPServerOp` to `observe`. Make the HTTP adapter one shared `func(in *Inbound, prop, next http.Handler) http.Handler` in the kernel, rather than one per net/http family. Wire one family and add one example. See `cloud/governance/dataplane/inbound/admission/README.md` for the details.
- **Trigger**: when the inbound governance design is settled, or when rate limiting, isolation, or fault injection rules have to go on an HTTP/RPC service.

### Historical drift in the observability gate `scripts/check-observability.sh` (filed 2026-12-17)

The gate has drifted away from the code, and the observability item in `check-all.sh` has been red for a long time. What has been fixed: declaration-family detection now covers both the `chain.{DB,Messaging,HTTP}Op()` constructors and the inline `chain.Observe{}` shape. The DB family used to report "no member found, so the whole family went silently dark", and email did the same. The "signs of instrumentation" on the positive list now include `chain.*Op(` and `observability.ServerObserve{`, which had produced false positives for http-server and milvus. The mongodb registration-gap section, which had already closed, was deleted. **What has not been fixed (about 40 items in 8 sections, and each one has to be judged as either "the gate is stale" or "the code really regressed")**: the emission-point path still points at `observe/client.go`, which is now `emitter.go`. The `RegisterAttempt` Reason rule for the four discovery backends scans the wrong place. The `observability.RefreshConf` / `config_<backend>` rules for the seven config backends refer to an API that no longer exists. The connection-state metric rule scans the starters while the code lives in `cloud/messaging/connstate`. The wiring pattern in the delegated sections for ants, http-client, and transaction-* has changed shape, and transaction-at-gorm still needs a check on whether its observability was really lost. There are three places in cloud where "an identity-type log key has no property of the same name".

### Structural Pitfalls and Ports

- ~~The default `:9090` of the built-in gs `SimpleHttpServer` collides with the default port of the starter-otel prometheus exporter~~. Resolved on 2026-12-04. Since 2026-12-17 the built-in server is removed as a whole, and the net/http server is configured per entry by `starter-http/server` with no default port. The resolution keeps `SimpleHttpServer` on `:9090` and changes the default of `spring.observability.metrics.port` to `9464`, which is the OTel Prometheus exporter convention, so the two can coexist. `metrics.port=0` can still hand `/metrics` over to starter-actuator to manage.
- If the first call to the governance `ExecutorFor` comes earlier than GoLive, which is when the providers register, then it falls back to the no-op, because the lookup is lazy. A test has to wait for readiness. `spring.resilience.driver` is now a static gs property. At startup the Driver is injected by bean name through `gs.TagArg`, and the property can be set either through `app.Property` or in a conf file.
- A dubbo example whose port is already taken reports a successful start (seen on 2026-12-30: `starter-dubbo/examples/stream` started next to `basic`, both on 20000). The driver logs `server serve failed with err: listen tcp 127.0.0.1:20000: bind: address already in use`, the application still prints `application started successfully`, and the process stays up. The smoke test fails on an `unimplemented: HTTP status 404 Not Found` from the other example's server, not on the bind error. Only this pair was run, so whether the other RPC starters behave the same is unchecked. Not fixed.
- ~~`starter-goframe` and the 4 contrib/goframe modules fail to build because of an upstream version conflict between `otelmetric v2.10.2` and `contrib/instrumentation/runtime`~~. Resolved on 2026-12-08: `starter-goframe` is now a pure server library and no longer depends on otelmetric or the prometheus exporter, so the conflict is gone. The 4 goframe examples are back under `use` in go.work. (On 2026-12-17 the 4 two-process contrib/goframe examples were deleted, because the examples of `starter-goframe` cover all of that capability, and `naming-etcd` was added on the http side.)

### To Be Run Later

- The docker smoke test for `starter-milvus` **has not gone through**. `milvusdb/milvus:v2.4.2` cannot be fetched on the current network: Docker Hub times out, daocloud returns 403, 1ms.run is not found, and xuanyuan returns 429. Code, build, and unit tests are all green, and `check.sh` is ready. Run it again once the network is back.
