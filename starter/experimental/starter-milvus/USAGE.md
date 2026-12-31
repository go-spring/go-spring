# starter-milvus Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified against the starter source
(`starter.go`, `config.go`, `client.go`, `guard.go`, `health.go`) and the runnable [examples/basic/](examples/basic/)
— file:line spot-checks in brackets below. **Milvus semantics and the milvus-sdk-go v2 API are
[Milvus's own documentation](https://milvus.io/docs/install-go.md)
([SDK](https://github.com/milvus-io/milvus-sdk-go))** — everything below is go-spring's increment.

**Activation**: any `spring.milvus` key (the module is `OnProperty("spring.milvus")`, a
prefix check [starter.go:34]). The prefix names the implementation, so `conf.BindEach`
binds every `spring.milvus.<name>` entry directly — no `backend` discriminator. Each entry
creates one `*StarterMilvus.Client` bean named `<name>`, plus a health indicator named
`milvus:<name>`.
**Honest scope note**: since the per-RPC governance guard landed (guard.go — gRPC client
interceptors on the SDK dial options), every Milvus RPC is transparently protected
(rate-limit/breaker/bulkhead/retry/timeout + fault injection) with no opt-in at the call
site. The starter only **declares** what each RPC is (`guard.go`: span name, the
`db.client` metric prefix, the `db.system`/`db.operation` labels, the full method path as
span/log detail); the **resilience layer emits** — the one point on the executor chain
inside the injected executor that sees a whole call, retries included — so every call
reports a call-level `db.client.operation.duration` histogram, an attempt-level
`db.client.attempt.duration` histogram and an access log tagged `_app_milvus_access`.
There is no self-built per-RPC span or instrument in this starter, and no separate
per-RPC trace layer for unguarded traffic — when governance is off the executor is a
transparent no-op and nothing is emitted. The health indicator remains the declared
liveness signal (§2.2, §6) — contributed unless the instance sets `health=false`.

---

## 1. Complete worked project

One service, one Milvus instance, health via actuator. File tree:

```
demo/
├── go.mod
├── main.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod** (deps that matter):

```
require (
    github.com/milvus-io/milvus-sdk-go/v2 v2.4.2
    go-spring.org/spring           v1.3.x
    go-spring.org/log              v0.1.x
    go-spring.org/starter-milvus   latest
    go-spring.org/starter-actuator latest   // optional: readiness endpoint
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-milvus"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** — inject the wrapper, run a real vector round trip (same shape as the
smoke-tested [examples/basic/main.go](examples/basic/main.go)):

```go
package service

import (
    "context"

    "github.com/milvus-io/milvus-sdk-go/v2/entity"
    "go-spring.org/spring/gs"
    "go-spring.org/starter-milvus"
)

type Service struct {
    // Always the wrapper type *StarterMilvus.Client. It embeds the SDK's
    // client.Client interface, so NewCollection/Insert/Search/Flush/... are all
    // promoted unchanged.
    Client *StarterMilvus.Client `autowire:"a"`
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) error {
            _ = s.Client.NewCollection(ctx, "docs", 8) // exists-already error: see §5
            _, err := s.Client.Insert(ctx, "docs", "",
                entity.NewColumnInt64("id", []int64{1}),
                entity.NewColumnFloatVector("vector", 8, [][]float32{
                    {0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8},
                }))
            if err != nil {
                return err
            }
            _ = s.Client.Flush(ctx, "docs", false)
            _ = s.Client.LoadCollection(ctx, "docs", false)
            sp, _ := entity.NewIndexFlatSearchParam()
            res, err := s.Client.Search(ctx, "docs", nil, "", []string{"id"},
                []entity.Vector{entity.FloatVector{0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8}},
                "vector", entity.L2, 1, sp)
            if err != nil {
                return err
            }
            _ = res // results[0].IDs carries the top-1 hit (examples/basic/ asserts id=1)
            return nil
        }
    })
}
```

**conf/app.properties** — the complete surface (copy of
[examples/basic/conf/app.properties](examples/basic/conf/app.properties), plus actuator):

```properties
# --- milvus instance "a" ----------------------------------------------------
spring.milvus.a.addr=127.0.0.1:19530
spring.milvus.a.database=default
# Auth keys, only when the cluster has auth on:
#spring.milvus.a.username=root
#spring.milvus.a.password=Milvus

# --- actuator (readiness folds in milvus:a) ---------------------------------
spring.actuator.addr=:9370
```

**Verify** (start Milvus first — [examples/basic/'s docker-compose.yml](examples/basic/docker-compose.yml)
brings up etcd + minio + milvus standalone):

```bash
docker compose -p gs-milvus-demo up -d   # milvus boot is slow (~60s)
go run .                                 # boot fails fast if 19530 is unreachable (needs ping=true; off by default)
curl -s :9370/readyz | grep milvus       # component "milvus:a" UP
grep -E 'round trip|Milvus' app.log      # the search above returned
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-milvus
  └─ gs.Module(OnProperty("spring.milvus")) fires when any spring.milvus key exists
        └─ conf.BindEach(p, "${spring.milvus}", ...)
              → one Config per <name> entry
              ├─ addr validated non-empty by the expr tag at bind time [config.go:30]
              ├─ Provide(newClient).Name(<name>).Destroy((*Client).Close) [starter.go:40-46]
              └─ Provide health.Indicator named "milvus:<name>", TagArg(<name>) picks the
                   right *Client, .As[health.Indicator]() [starter.go:49-51]

gs.Run()
  ├─ ctor newClient [starter.go:69]: NewClient(ctx, c, center)
  ├─ NewClient [client.go:82] owns the whole assembly — dial + guard + governance:
  │   client.NewClient(ctx, {Address, Username, Password, DBName,
  │   DialOptions: guardDialOptions(slot)}) — gRPC dial with the guard
  │   interceptors installed (inert until governance is applied); it also builds a
  │   second SDK client with lazyDialOptions() (no guard) and retains it as raw
  │   probe client. Both are built without dialing: WithBlock is dropped and
  │   DisableConn skips the SDK's constructor Connect RPC, so construction does
  │   not touch the backend; gRPC connects lazily on the first RPC
  ├─ ...then fixes identity and applies governance:
  │   service = ServiceLabel("milvus", addr) →
  │   center.ExecutorFor("milvus", service) — the injected *outbound.Runtime the ctor
  │   hands in → (fault-wrapped mgr.ExecutorFor) → slot.apply — the
  │   interceptors guard every business RPC from here on; the resilience manager is required, so the center is always present
  ├─ ping=true only: fail-fast probe HealthCheck (ListCollections once on the raw probe client),
  │   error → Close()+boot fails [starter.go:89] — a wrong address or bad credential never reaches "serving"
  ├─ readiness: indicator repeats HealthCheck (the same ListCollections probe on the raw client) periodically
  └─ SIGTERM → Close [client.go:94]: exec.Close() then governed + raw gRPC conns both close
```

There is no `Init` hook: `newClient` assembles the client (dial + guard + governance) and only
then probes it, so a failed probe means the bean is never created and dependent beans never wire
against a dead client.

### 2.2 One operation through the ACTUAL layers

`Search(ctx, "docs", ...)` passes through exactly **two** layers:

1. The wrapper struct — `Client` embeds the raw `client.Client` [client.go], so its full
   method set is promoted and it intercepts nothing at the method level; the guard rides
   below it, at the gRPC layer.
2. milvus-sdk-go → gRPC client → **guard interceptors** (executor: limiter/breaker/
   bulkhead/retry/timeout wrapped by the resilience observer, with fault injection outermost) → server.

That is the whole story, plus the guard. **The guard is a gRPC interceptor chain**
[guard.go]: `NewClient` passes custom dial options, so the SDK's own `DefaultGrpcOpts`
(keepalive, connect backoff, 2GB recv limit) are re-added first and the guard
interceptors (unary + stream-open) appended — additive, not a replacement. The
interceptors read a per-client slot that `NewClient` creates, applies with
`center.ExecutorFor("milvus", "milvus:<addr>")`, and keeps private — the slot cannot appear
in an exported signature, so the constructor owns both the dial and the governing step.
The executor is built from the `*resilience.Manager` and
`*clientfault.Manager` carried by the injected `*outbound.Runtime`
(the resilience manager is required — the container always supplies it).
`NewClient` also dials a second SDK connection without the guard interceptors and retains it as the
raw probe client, so `HealthCheck` bypasses governance by construction (the raw connection is
closed in `Close`). The interceptor is also the **declaration seam**: it puts the RPC's identity on the
caller's context before `exec.Execute` runs (`chain.WithOperation(ctx, operation(method))`),
and the emitter inside the executor reads it at Execute entry — the one place that sees the
whole call, retries included — to name the span, the `db.client.*` metrics and the access log.
Declaring inside the executor's fn would be read by nobody (per attempt), so it is placed here,
outside. Every RPC — collections, indexes, search, insert — rides it with zero call-site
changes, the same transparent per-request stance as the other NoSQL starters. The other signal
this starter emits itself is the health indicator (not per-call). `milvus:<name>` is registered
unless the instance sets `health=false`; its probe goes straight to the raw client —
`HealthCheck`'s one `ListCollections` round trip verifying reachability AND auth [health.go].

---

## 3. Per-key behavior reference

All keys live under `spring.milvus.<name>.` — the prefix names the implementation; every
entry is an instance, bound per instance via `conf.BindEach` (NOT the absolute-property
starter-Pool rule). Verified against `grep -rhoE 'value:"[^"]+"'` — the table covers every
tag, both directions.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `addr` | string | — | **required**, validated non-empty by the expr tag `$ != ''` [config.go:30]. Milvus gRPC endpoint `host:19530`, written without a scheme. TLS is the `tls` block below; the SDK's own `https://` handling (an empty TLS config, port defaulting to 443) stays as it was, and the block's credentials replace it when both are present. | Missing/empty → bind-time error before any dial. Wrong host/port → error on first use (or the ctor's fail-fast probe aborting boot when `ping=true`). |
| `database` | string | `default` | Passed as `DBName` to `client.NewClient` [starter.go:65]. | Nonexistent DB → error on first use (or the ListCollections probe at boot when `ping=true`). |
| `username` | string | `""` | Auth credential; both halves must be set together when the cluster has auth on. ⚠ `username` without `password` (or vice versa) is silently half-sent. | Wrong pair → auth error on first use (or the probe at boot when `ping=true`). |
| `password` | string | `""` | See `username`. | See `username`. |
| `ping` | bool | `false` | Startup connectivity probe: when true the ctor runs `HealthCheck` (a `ListCollections`) once and fails the boot if it errors, restoring fail-fast. Off by default so a server that is not up yet does not block startup. | `ping=true` against a down server → boot error `milvus: startup probe failed`. |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: lazy connection establishment, auth and one trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off, not a longer wait. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `health` | bool | `true` | Whether this instance contributes a `health.Indicator` (name `milvus:<name>`) for the actuator's readiness/startup probes. Set false to keep the instance out of the aggregated health report. | `health=false` → no `milvus:<name>` component in `/readyz`. |
| `tls.enabled` | bool | `false` | Turns TLS on for the gRPC connection. The client `*tls.Config` is built from the block and appended to the SDK's `DialOptions` as transport credentials [client.go]; the SDK prepends its own (insecure) credentials and grpc keeps the last ones set, so the block wins. Both the governed client and the raw probe client carry it. | On with unreadable files → construction error `milvus: build tls ...`; the instance bean is not created. |
| `tls.cert-file` / `tls.key-file` | string | `""` | Client key pair (PEM) presented when the cluster requires client certificates. Set both or neither. | One set, one empty → construction error `tls: cert-file is set but key-file is empty` (or the reverse). |
| `tls.ca-file` | string | `""` | PEM bundle of root CAs used to verify the Milvus server; empty uses the host's default root set. | Private CA without it → every RPC fails the handshake (`connection error ... x509`), or the `ping=true` probe aborts boot. |
| `tls.server-name` | string | `""` | Name verified against the server certificate; empty verifies the dialed host. | Mismatch → handshake failure `x509: certificate is valid for ..., not ...`. |
| `tls.insecure-skip-verify` | bool | `false` | Skips server certificate verification. Local testing only. | On in production → the connection accepts any server, silently. |

No `driver` registry, no `mode` (one topology: standalone/cluster is server-side), no
discovery, no otel keys — governance (resilience + fault) arrives via the shared
`spring.governance.*` rules consumed by the per-RPC guard, not a milvus-specific key.

---

## 4. Verification & fault drills

### 4.1 Health via actuator

```bash
curl -s :9370/readyz | grep milvus       # "milvus:a": UP
docker stop gs-milvus-demo-milvus-standalone-1
curl -s :9370/readyz                    # flips DOWN (503) on the next probe cycle
```

The component error body carries the gRPC error verbatim — that distinguishes reachability
(`Unavailable`) from auth (`Unauthenticated`).

### 4.2 Fail-fast probe (server down at boot, `ping=true`)

```bash
docker compose -p gs-milvus-demo down && go run .   # with the instance's ping=true
# exits non-zero from the ctor (ListCollections on a dead port) — never reaches "serving"
# with the default ping=false the boot succeeds and the first RPC fails instead
```

### 4.3 Confirm the guard's silence (honest drill, governance off)

```bash
curl -s :9370/metrics | grep -i milvus   # nothing from this starter with governance off
grep _app_ app.log | grep -i milvus      # the access log; empty with governance off
```

With governance off (no policy-root beans in the container / no `spring.governance.*` rules) expect empty output for
both: the guard executor is a no-op and the only signal this starter emits is the health
component. Turn governance on and the declared-identity signals appear — the `db.client.operation.duration`
and `db.client.attempt.duration` histograms plus the `_app_milvus_access` access log — alongside
the `resilience.*` outcome metrics. Milvus's own server metrics live on the server's `:9091`
(exposed by the examples/basic/ compose), not through this client.

### 4.4 Round-trip smoke (same shape as examples/basic/check.sh)

```bash
grep "round trip" app.log    # the marker check.sh greps ("Milvus round trip OK: hit id= [1]")
```

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails in ctor, gRPC `Unavailable`/timeout | Milvus not up yet (boot is slow) or wrong `addr` | Wait for port 19530 (`(exec 3<>/dev/tcp/127.0.0.1/19530)`), fix `addr`. |
| Boot fails with `Unauthenticated` | Auth on but `username`/`password` missing or wrong | Set both halves; ⚠ half a pair is silently ignored. |
| Boot fails listing collections, server reachable | `database` does not exist | Point `database` at an existing DB (Milvus ≥2.3). |
| `NewCollection` fails on restart | Collection already exists from a previous run | Drop it first or tolerate the error (examples/basic/'s check.sh uses a fixed name). |
| Search returns empty / no results | Forgot `Flush` + `LoadCollection` before searching (SDK semantics) | Flush then load, as in examples/basic/main.go:80-85. |
| Health DOWN though queries work | Indicator's `ListCollections` needs the same DB/auth as the client | Inspect the component error body in /readiness. |
| No traces/metrics/access log for Milvus ops | Governance is off (the executor is a no-op) | Turn governance on (a configured rules source + `spring.governance.*` rules); then `db.client.*` metrics + `_app_milvus_access` appear. Server-side :9091 metrics never go through this client. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 8 tags (all effective; the `tls` tag expands to 6 keys) |
| Required | 1 (`addr`) |
| Quickstart external deps | 3 in compose (etcd + minio + milvus standalone) |
| "Watch out" entries | 2 (auth pair, interceptor dial-option escape hatch) |

Design suspects (audit ledger — kept and extended):

- Health indicator is per instance (`health=false` opts out); the startup probe is opt-in
  (`ping=true`) — the `health`/`ping` pair replaces redigo's `health.enabled`/`startup-ping`.
- ~~No TLS key~~ resolved 2026-12-31: the shared `tls` block is mapped into the SDK's
  `DialOptions` in one place (`tlsDialOptions`), so TLS no longer depends on the address
  scheme or on forking `newClient`.
- ~~Missing instrumentation~~ resolved: `guard.go` declares each RPC's identity and the
  resilience layer emits the `db.client.*` signals + access log from the guard interceptors.
  Still open: an interceptor `DialOptions` escape hatch on Config — an app wanting to add
  its own interceptor (auth tokens, custom tracing) must fork `newClient`.
