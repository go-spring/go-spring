# starter-s3 Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `driver.go`, `client.go`,
`s3_test.go`) and the runnable [examples/basic/](examples/basic/)
(smoke-verified against MinIO via docker-compose). **Object-storage operation semantics
(bucket/object APIs, retention, versioning) are [minio-go's documentation](https://github.com/minio/minio-go)**
— everything below is go-spring's increment: configuration, wiring, opt-in fail-fast startup,
per-request instrumentation, resilience, health.

**Activation**: `gs.OnProperty("spring.s3")` gates a gs.Module; the `spring.s3` prefix names
the implementation, so every `spring.s3.<name>` entry is an instance and creates one
`*Client` bean named `<name>` plus one health indicator named `s3:<name>`. There is no
`backend` discriminator. No keys → no beans.

The starter speaks the S3 protocol through **minio-go**, so one config surface covers MinIO
and AWS S3 natively and the S3-compatible endpoints of other clouds (Aliyun OSS, Tencent
COS, ...) — see README compatibility notes.

---

## 1. Complete worked project

A service storing objects in MinIO with health probes, per-request instrumentation and
governance-guarded access. File tree (mirrors the smoke-verified [examples/basic/](examples/basic/)):

```
demo/
├── go.mod
├── main.go
├── storage.go
└── conf/
    └── app.properties
```

**go.mod** (module deps that matter):

```
require (
    github.com/minio/minio-go/v7   latest   # transitive, pulled by the starter
    go-spring.org/spring           v1.3.x
    go-spring.org/starter-s3       latest
    go-spring.org/starter-actuator latest   # optional: readiness endpoint
    go-spring.org/starter-otel     latest   # optional: real span/metric export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-s3"
)

func main() { gs.Run() }
```

**storage.go** — the application's entire storage surface:

```go
package storage

import (
    "context"

    "github.com/minio/minio-go/v7"
    "go-spring.org/spring/gs"

    "go-spring.org/starter-s3"
)

// Service injects one named client. *Client is the whole surface: it embeds the
// raw *minio.Client, so every SDK method (PutObject, GetObject, StatObject, ...)
// is promoted. A second endpoint is a pure config change plus another field.
type Service struct {
    Client *StarterS3.Client `autowire:"a"`
}

func init() {
    gs.Provide(&Service{}).As[gs.Rooter]()
}

// Put demonstrates one upload; the declaration/resilience transport sits inside
// the client, so this call is already declared, spanned, metered, logged and
// governance-guarded (see §2.3).
func (s *Service) Put(ctx context.Context, bucket, key string, b []byte) error {
    _, err := s.Client.PutObject(ctx, bucket, key,
        bytes.NewReader(b), int64(len(b)), minio.PutObjectOptions{ContentType: "text/plain"})
    return err
}
```

**conf/app.properties** — the complete, commented surface (examples/basic/ config extended):

```properties
# --- s3 client "a" (one instance per spring.s3.<name> entry) ----------------
spring.s3.a.endpoint=127.0.0.1:9000        # host:port, no scheme
spring.s3.a.access-key-id=minioadmin
spring.s3.a.secret-access-key=minioadmin
spring.s3.a.region=us-east-1
spring.s3.a.use-ssl=false
# path style keeps the demo friendly to S3-compatible clouds that reject
# virtual-host addressing.
spring.s3.a.bucket-lookup=path
# connection pool (the shared pool block, mapped onto the HTTP transport):
#   max-active  per-host ceiling on connections, requests beyond it wait
#   max-idle    keep-alive depth per host, 0 parks nothing
#   max-lifetime has no counterpart here (net/http retires by idle age) and is dropped
spring.s3.a.pool.max-active=20
spring.s3.a.pool.max-idle=10

# a second client against the same cluster shows multi-instance wiring
spring.s3.b.endpoint=127.0.0.1:9000
spring.s3.b.access-key-id=minioadmin
spring.s3.b.secret-access-key=minioadmin

# --- actuator (folds the s3:<name> indicators into readiness) -----------------
spring.actuator.addr=:9370

# --- governance (optional: retry/limiter/breaker/fault under s3:<endpoint>) ---
# (the file source is wired in source.go; no property key)
```

Local dependency: `cd examples/basic/ && docker compose up -d` (MinIO :9000/:9001, plus an
`initbucket` job that creates `go-spring-example`).

**Verify** (isomorphic to examples/basic/check.sh's assertions):

```bash
go run .                                                  # examples/basic/ prints "Object round trip OK:"
curl -i :9370/readyz ; curl -s :9370/readyz | grep -o 's3:a[^,}]*'   # indicator health
curl -s :9370/metrics | grep -E 's3.*client|duration' | head        # per-request metrics (with otel)
mc ls local/go-spring-example                              # via the compose network, if mc present
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-s3
  └─ init(): gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")
        — the bundled Driver bean, registered unconditionally; an application Driver bean coexists
     gs.Module(gs.OnProperty("spring.s3"), ...) — a Module so each instance's
        *Client can be paired with a same-named health.Indicator and registration diagnostics

gs.Run()
  ├─ flatten.WithoutMapKeys(p, "spring.s3", []string{"default-driver"})
  ├─ conf.BindEach(p, "${spring.s3}", func(name, c)) → one Config per instance name
  ├─ per instance:
  │    ├─ r.Provide(newClient, gs.ContextArg(), gs.ValueArg(name), gs.ValueArg(c), gs.TagArg(c.Driver))
  │    │      .Name(name).Destroy((*Client).Close)
  │    │      — the *outbound.Runtime is injected by type
  │    ├─ when c.Health is true:
  │    │    r.Provide(func(w *Client) *health.Indicator {
  │    │        return &health.Indicator{Name: "s3:" + name, Probe: w.Probe}
  │    │    }, gs.TagArg(name)).Name("s3:" + name)
  │    ├─ newClient: the Driver bean (required — always present; the entry selects
  │    │      it by name: spring.s3.<name>.driver = <bean-name>; empty means the
  │    │      single Driver bean in the container, fine only while the bundled
  │    │      DefaultDriver is the only one; an application Driver must be named
  │    │      and selected explicitly, else boot fails as ambiguous; naming a
  │    │      missing bean fails startup)
  │    │      → d.CreateClient(ctx, name, cfg, runtime):
  │    │        static creds + region + bucket-lookup + a DynamicTransport(NewTransport(pool))
  │    │        as minio.Options.Transport (the pool comes from the entry's pool block)
  │    │      → NewClient builds the *Client wrapper:
  │    │        serviceLabel = "s3:<endpoint>"; exec =
  │    │        runtime.ExecutorFor("s3", serviceLabel, nil, cfg.TimeoutRetry);
  │    │        NewTransport's PoolStats registered via runtime.PoolObserver (pool=<label>);
  │    │        resilience.NewRoundTripper builds request identity through operation, then
  │    │        runs the executor; a raw probe client is also built over the same base pool;
  │    │        finally Swap installs the transport
  │    ├─ ping=true only: context.WithTimeout(cp, PingTimeout), then client.Probe(ctx) —
  │    │      ListBuckets on the retained raw client straight to the pool (no executor);
  │    │      failure calls client.Close() and aborts startup
  ├─ Run / serve: readyz folds in every s3:<name> indicator (needs starter-actuator)
  └─ SIGTERM: the pool observer's PreStop unregisters every pool metric at once; Close()
        closes idle connections and releases the resilience executor;
        minio holds no session to close
```

### 2.2 Why DynamicTransport exists (rationale from source)

minio-go fixes the `http.Transport` inside `minio.Options` at construction and exposes no
setter, while the real transport (declaration + resilience) is assembled by the wrapper
**after** the client exists.
`DefaultDriver.CreateClient` therefore installs a thin `DynamicTransport` — an atomic
RoundTripper indirection based on `atomic.Pointer[roundTripperBox]` (an interface cannot be
stored in `atomic.Pointer` directly, so it sits behind a box; the active tripper is one of several
concrete types and is read lock-free on every request) — and returns the `*Client` wrapper built
over it: `NewClient` swaps the declaration + resilience stack in (`resilience.NewRoundTripper`,
whose executor comes from `runtime.ExecutorFor("s3", "s3:<endpoint>", nil, cfg.TimeoutRetry)`
on the injected `*outbound.Runtime`). Until the swap happens, requests pass straight through to
the connection pool underneath (`Transport`, built by `DefaultDriver` from the entry's `pool`
block — net/http's own pool, its live counters reported in the family's `connpool.PoolStats`
and registered with the runtime's pool observer).

### 2.3 One upload, layer by layer

`PutObject(ctx, bucket, key, ...)`:

1. `Client.PutObject` is the raw `*minio.Client`'s method (promoted), which signs the request (SigV4
   static credentials) and issues the HTTP request through the configured transport — the
   swapped-in resilience transport.
2. Resilience round-tripper (client.go): it builds the request's identity through
   `operation` — `db.system=s3`, `db.operation=PUT` (bounded, becomes a metric label), and
   `db.statement=/bucket/key` (per-call detail) with span name `"PUT /bucket/key"` — and
   passes it explicitly to the executor at `Execute` entry, so the emitted call covers every
   attempt (retries included); a declaration made per attempt inside the executor would be
   read by nobody.
3. The request enters the executor built at
   construction for service `s3:<endpoint>` from the `*outbound.Runtime` the ctor passed
   down (`*resilience.Manager` / `*clientfault.Manager` beans) — retry / rate-limit /
   circuit-breaker / bulkhead when a governance rules source applies them (hot-reloadable through
   the governance center); the resilience manager is required and always supplied by the
   container, so there is no unmanaged/observe-only fallback. The
   `*clientfault.Manager` (nil-safe) may inject failures for drills. This executor is the SINGLE
   emitter: it opens the call span, records the call-level `db.client.operation.duration`,
   the attempt-level `db.client.attempt.duration` per retry, and writes one access log —
   covering the whole call, retries included (minio-go ships no OTel hooks of its own).
   minio-go retries request errors internally by default: `minio.MaxRetry` is a
   package-level var (10 by default) with no per-client switch, and its retry loop wraps
   this governed transport — left on, a governance rejection (rate limit, open circuit,
   call timeout) is retried inside minio up to 10 times, each attempt re-entering the
   resilience stack. Retries belong to the governance configuration, so the starter sets
   `minio.MaxRetry = 1` in `init()`; this is process-wide and also applies to other minio
   clients in the process, and code needing another value can set it in a later init or
   in `main`.
4. The response unwinds: the emitter writes the span attributes, the metrics and the
   access-log line via the `_app_s3_access` tag at the log package's native levels — an error
   at Warn, a success carrying detail (the URL path) at Debug, a plain success at Info;
   minio-go returns the object info to the caller.

### 2.4 Health

`Client.Probe` (client.go) probes with `ListBuckets` — it verifies both endpoint
reachability **and** that the credential pair is accepted. It is the single liveness
implementation: the startup probe in `newClient` and the health indicator both call it.
The indicator is registered per instance in `starter.go` under `s3:<name>` as a
`health.Indicator`, so an app importing starter-actuator gets S3 readiness folded
into `/readiness` with no extra wiring. The probe does NOT run the governed executor:
`Client.Probe` uses a retained raw `minio.Client` over the same base connection pool
(never the `DynamicTransport`), so the exemption is by construction — a tight limiter, an
open breaker or a fault rule cannot report a live client as dead, and probe traffic is
absent from the family metrics rather than filtered out of them (the redis probe's shape).

---

## 3. Per-key behavior reference

Prefix `spring.s3.<name>.*` for the ctor-bound `Config` keys (config.go).

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `driver` | string | — | Names the `Driver` bean that assembles the client. Empty inherits `spring.s3.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. | Naming a missing bean → startup error. |
| `spring.s3.default-driver` | string | `""` | | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error. |
| `endpoint` | string | — | **Required** (`expr:"$ != ''"`). `host:port` without scheme; a path, a scheme or an empty host is rejected at bind time. | Missing/empty → bind-time validation error at startup. |
| `access-key-id` | string | — | **Required**; static SigV4 credential. | Missing → startup error; wrong → error on first use (or the ListBuckets probe rejects boot when `ping=true`). |
| `secret-access-key` | string | — | **Required**; static SigV4 credential. | Same as above. |
| `session-token` | string | — | Optional third element (temporary credentials). | Permanent creds + stale token → signature rejected on first use (or at the boot probe when `ping=true`). |
| `region` | string | us-east-1 | Bucket region passed to minio.Options. | Wrong region → signature/redirect errors on region-aware endpoints (may pass the probe against region-agnostic MinIO, then fail per-bucket). |
| `use-ssl` | bool | false | HTTPS towards the endpoint (`Secure` in `minio.Options`) — decides whether TLS is used. Pair it with the `tls` block for certificate verification; without `tls` the host's root store verifies the server. | false against an TLS-only endpoint (or true against plaintext) → boot probe fails. |
| `tls.*` | block | `tls.enabled=false` | Shared `security.TLSConfig` block: `tls.enabled`, `tls.cert-file`/`tls.key-file`, `tls.ca-file`, `tls.server-name`, `tls.insecure-skip-verify`. When enabled it is mapped onto the pool's `TLSClientConfig` (set in `driver.go` on the freshly built pool), covering a private CA, mTLS, a peer-name override and skip-verify; whether HTTPS is used still follows `use-ssl`. `tls.enabled=true` conflicts with `use-ssl=false` and `Config.Validate` rejects the pair at bind time. | Unreadable/unparsable cert or CA file → boot error `s3: tls`; `tls.enabled=true` with `use-ssl=false` → bind error. |
| `bucket-lookup` | string | auto | `auto` \| `virtual-host`/`dns` (aliases, `BucketLookupDNS`) \| `path`. | Some S3-compatible clouds only serve path style → wrong style yields per-request addressing failures. Unknown value → startup error listing valid values. |
| `ping` | bool | `false` | Startup connectivity probe: when true the ctor calls `Client.Probe` within the `ping-timeout` budget (one `ListBuckets` on the retained raw client straight to the same base pool, bypassing the governed executor) and fails the boot if it errors, closing the client; restores fail-fast. Off by default so an endpoint that is not up yet does not block startup. | `ping=true` against a wrong endpoint / rejected credentials → boot error "failed to reach s3 endpoint …". |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `pool.max-active` | int | `10` | Per-host ceiling on connections in flight (`MaxConnsPerHost`); a request beyond it waits for the next release. | Large uploads holding many connections starve small ones; the ceiling queues rather than refusing. |
| `pool.max-idle` | int | `5` | Keep-alive depth per host (`MaxIdleConnsPerHost`); parked beyond it are closed. `0` parks nothing — every request dials afresh. | `0` under load → a dial per request; the `connpool.acquire.total{outcome="dialed"}` counter climbs. |
| `pool.max-lifetime` | duration | `2m` | Accepted and **dropped**: net/http retires a connection by how long it has sat idle (90s), never by total age. | No effect here; rotating connections is the idle timeout's job. |
| `timeout` | duration | `0` | Wall-time budget of the whole `Execute` (retries and backoff included) as one context deadline covering every stage; when 0, the static baseline adopts `Conservative`'s 3s; a pushed rule wins. | Too small → the call is cut off with `chain.ErrCallTimeout`. |
| `connect-timeout` | duration | `0` | Per-round **connection establishment** budget: read by `Transport`'s `DialContext` via `chain.RoundFrom` and applied as `min(connect-timeout, 30s static dial cap, remaining round budget)`; when 0, adopts `Conservative`'s 1s; it can only tighten. The TLS handshake has its own 10s static cap. | Too small → slow healthy establishments fail; blackholed endpoints fast-fail as intended. |
| `retry-writes` | bool | `false` | Lifts the no-retry guard on write requests: HTTP PUT/POST/DELETE/PATCH (PutObject, DeleteObject, multipart upload, bucket changes) then follow the retry policy; reads (GET/HEAD) are unaffected. A request whose body is a one-shot stream (no `GetBody`) is still never replayed by the HTTP adapter, whatever this key says. | Off: writes are not retried. On: duplicated side effects are the configurer's responsibility. |
| `retry.*` | group | all 0 | Static retry baseline: `max-retries` (extra attempts; 0 = no retry), `initial-interval`, `multiplier`, `max-interval`, `randomization-factor`, `retry-budget` (label-level rules only; caps in-flight retries per executor). Applies only to retryable calls: reads (GET/HEAD) follow the schedule, writes (PUT/POST/DELETE/PATCH) require `retry-writes=true`, and a `NoRetry` call runs once. A pushed rule wins. | Retry rules with `retry-writes=true` on writes → duplicated requests. |
| `health` | bool | `true` | Whether this instance contributes a `health.Indicator` (name `s3:<name>`) for the actuator's readiness/startup probes. Set false to keep the instance out of the aggregated health report. | `health=false` → no `s3:<name>` component in `/readiness`. |

> minio-go's internal retry is turned into one attempt at starter assembly (process-wide
> `minio.MaxRetry = 1`, see §2.3); it is not a config key and cannot be set per instance.

---

## 4. Verification & fault drills

### 4.1 Object round-trip drill (same path as examples/basic/check.sh)

```bash
cd examples/basic/ && docker compose up -d && go run .   # asserts put→read→stat→remove, prints marker
curl -s :9370/readyz | grep -o '"s3:a[^"]*":[^,}]*'   # indicator UP (with actuator)
```

The examples/basic/ self-asserts `bytes.Equal(got, content)` after GetObject — any transport-level
corruption fails the run.

### 4.2 Fail-fast drill (`ping=true`)

Set `spring.s3.a.secret-access-key=wrong` (and the instance's `ping=true`): boot aborts
with `failed to reach s3 endpoint ... (the request signature we calculated does not match ...)`.
The probe (ListBuckets) exists so credential/endpoint mistakes never reach first use; with the
default `ping=false` they surface on the first object operation instead.

### 4.3 Health drill

Stop MinIO (`docker compose stop minio`) while the app runs: `curl :9370/readyz` flips the
`s3:a` component to DOWN (probe = ListBuckets). Restart and it recovers — the indicator is
per-request, not latched.

### 4.4 Instrumentation drill

With starter-otel imported, generate one upload and read the signals: a client span
named `PUT /go-spring-example/hello.txt` (attributes `db.system=s3`, `db.operation=PUT`,
`db.statement` carrying the URL path, truncated at 512 bytes), the
`db.client.operation.duration` histogram plus the attempt-level
`db.client.attempt.duration` histogram and the `db.client.active_requests` gauge, and
the access-log line under the `_app_s3_access` tag — an errored operation logs at Warn, a
successful one carrying the URL-path argument logs at Debug, a plain success at Info.
The pool reports through the shared `connpool.*` instruments tagged `pool="s3:<endpoint>"`:
`connpool.conn.active` / `connpool.conn.idle` water levels against `connpool.conn.limit`,
and `connpool.acquire.total` by outcome (`hit` = a parked connection reused, `dialed`,
`failed`; `exhausted` is never reported — a request held back by `max-active` queues
inside net/http silently).
`db.operation` is the HTTP method (bounded — a metric label); `db.statement` is the URL
path (per-call, span + log only).

### 4.5 Fault/resilience drill (needs governance: a configured rules source)

Applies per endpoint service label `s3:127.0.0.1:9000`: a governance rule with
`fault.rules[]` whose `service` names that label (and a `rate`) makes a fraction of
uploads fail through the executor —
observable as outcome-tagged spans/counters from the resilience layer. Flip the rule
file to withdraw (hot-reload through the governance source). Write requests (PUT/POST/DELETE/PATCH) are `NoRetry` by default and follow the governance
`retry.*` schedule only with `retry-writes=true`; even then the HTTP adapter does not replay a
request whose body is a one-shot stream (no `GetBody`, as with streamed `PutObject` /
`UploadPart` bodies), so such uploads still run once.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Startup aborts "failed to reach s3 endpoint" | endpoint down, wrong port, `use-ssl` mismatch, or bad credentials | The probe error carries the underlying cause (signature mismatch ⇒ creds; connection refused ⇒ endpoint/ssl). |
| Startup aborts on `bucket-lookup` | invalid style string (rejected by the key's expr at bind time) | One of auto / virtual-host / dns / path. |
| "client transport is not swappable" at construction | a custom Driver handed `NewClient` no `DynamicTransport`, so the stack cannot be installed | Hand it the `NewDynamicTransport(base)` you gave `minio.Options.Transport` — an ungoverned client is never handed out. |
| Works against MinIO, 404/redirect on cloud X | virtual-host addressing not supported there | `bucket-lookup=path`. |
| readyz DOWN though app works | credential rotation invalidated the pair after boot | The indicator probes live; refresh credentials / restart. |
| Two instances → container duplicate-bean error on health | (historical) indicator registered without `.Name` | Current code registers `s3:<name>` — keep that pattern when copying it for your own starters. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 17 top-level keys (including the `pool` / `tls` / `retry` blocks) + 6 `retry` subkeys |
| Required | 3 (endpoint, access-key-id, secret-access-key) |
| Quickstart external deps | 1 (MinIO / any S3 endpoint) |
| "Watch out" entries | 5 |

Design suspects (for the audit ledger; first two carried over from the previous edition):
- Client assembly is a `Driver` container bean (the bundled DefaultDriver registered
  unconditionally, a company bean coexists with it; an entry selects one by name through `driver`);
  the dynamicTransport handshake between driver and wrapper is implicit.
- `bucket-lookup` accepts both "virtual-host" and "dns" aliases for one mode — mild config
  surface redundancy.
- The health probe and the fail-fast probe are the same ListBuckets call, now defined once in
  `Client.Probe`; the health indicator and the `newClient` startup probe both delegate to it,
  and the probe's exemption lives in its retained raw client (`Client.raw`) over the base pool.
