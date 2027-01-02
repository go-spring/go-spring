# starter-config-nacos Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `starter_test.go`),
the core import grammar (`spring/conf/provider/provider.go:74-104`)
and the refresh chain (`spring/gs/internal/gs_app/app.go`), and the docker-gated smoke-verified
[examples/basic/](examples/basic/). **Nacos's own semantics (dataId / group / namespace, server deployment,
console usage) are the [Nacos docs](https://nacos.io/en/docs/v2/guide/user/config-history/)** —
everything below is go-spring's increment.

**Nacos 3.2+** — the v1 HTTP API is gone; go-spring's reads/listens use the
SDK's gRPC path and work on 2.x/3.x. The `curl` commands in this document target
Nacos 2.x; use the console or the SDK on 3.x.

**Activation** — a single role: active whenever a `nacos:` entry appears in
`spring.config.import` (the blank import registers the provider: `starter.go:49`). No `enabled`
key.

Governance rule sourcing from Nacos now lives in its own module,
`go-spring.org/starter-governance-nacos` (`spring.governance.source` with its `data-id.<root>` table).

---

## 1. Complete worked project

A service whose configuration lives in Nacos, with one hot-reloadable field. File tree
(isomorphic to the smoke-tested [examples/basic/](examples/basic/)):

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
└── docker-compose.yml          # nacos server for local dev
```

**go.mod** (module deps that matter):

```
require (
    github.com/nacos-group/nacos-sdk-go/v2 v2.3.2   // pulled transitively
    go-spring.org/spring                v1.3.x
    go-spring.org/starter-config-nacos  latest
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-config-nacos"
)

// Demo binds a dynamic field sourced from the imported Nacos dataId.
// Only gs.Dync[T] hot-reloads; a plain field keeps its startup value.
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}

func init() {
    // Export as gs.Rooter so the container creates it eagerly even though
    // nothing autowires it.
    gs.Provide(&Demo{}).As[gs.Rooter]()
}

func main() { gs.Run() }
```

**conf/app.properties** — the complete surface actually used:

```properties
# Import configuration from the Nacos config server. "optional:" lets the app
# start even when the data id does not exist yet; the value is filled in once
# published and refreshed live via the provider's change listener.
spring.config.import=optional:nacos:127.0.0.1:8848/gs-config-demo?group=DEFAULT_GROUP&format=properties
```

**docker-compose.yml** (copy of the examples/basic/'s — note the gRPC port `9848`; the v2 SDK talks
gRPC at main-port + 1000, so exposing only 8848 breaks it):

```yaml
services:
  nacos:
    image: nacos/nacos-server:v2.4.3
    environment:
      MODE: "standalone"
    ports:
      - "127.0.0.1:8848:8848"
      - "127.0.0.1:9848:9848"
```

**Verify** (cold load, then hot reload without restart):

```bash
docker compose up -d
# wait for readiness (Nacos boots slowly, ~1-3 min)
curl -fsS http://127.0.0.1:8848/nacos/v1/console/health/readiness

# seed the dataId via the HTTP open API
curl -fsS -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
     -d 'dataId=gs-config-demo&group=DEFAULT_GROUP&content=demo.message=hello-v1'
# must print: true

go run .          # app starts; logs "load nacos config success" (data_id=gs-config-demo group=DEFAULT_GROUP)

# hot-reload: publish a new version; the app's gs.Dync field updates WITHOUT restart
curl -fsS -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
     -d 'dataId=gs-config-demo&group=DEFAULT_GROUP&content=demo.message=hello-v2'
# tail the app logs / observe the field; the examples/basic/'s automated form is ./examples/basic/check.sh
```

The [examples/basic/](examples/basic/main.go) automates exactly this loop (publish + poll up to 15 s +
assert) and `examples/basic/check.sh` is the docker-gated smoke gate.

---

## 2. Assembly & timing

### 2.1 When imports resolve — pre-bean, and why

```
blank-import starter-config-nacos
  └─ init(): conf.RegisterProvider("nacos", newNacosCtrl())      starter.go:49

gs.Run()
  ├─ App.Start(): app.p.Refresh()                                     app.go "Start"
  │    └─ loads conf/app.properties → sees spring.config.import
  │         └─ conf.Load("optional:nacos:...")                        provider.go:74
  │              ├─ cut "optional:" prefix → optional=true            provider.go:85
  │              ├─ cut "nacos:" prefix → provider lookup             provider.go:89
  │              └─ nacosCtrl.Load(optional, source)                  starter.go:263
  │                   ├─ parseSource → configSource                   starter.go:142
  │                   ├─ clientFor (cached per server|ns|user|pass)   starter.go:237
  │                   ├─ registerWatch (deduped; installed before read) watch.go:96
  │                   ├─ GetConfig → reader.Read(format) → flatten    starter.go:303
  │                   └─ keys merged into the layered property storage
  ├─ IoC container wiring
  ├─ Runners → Servers → ready
```

Imports resolve **before any bean is wired** because every bean's `value:"${...}"` tag binds
against the *merged* property storage — remote keys must already be present for binding to see
them. Consequence: the provider itself cannot be an injected bean; it is a package-level
controller registered in `init()`, and on a change it reaches the refresh through the
process-level `gs.RefreshProperties(ctx)` facade (no bean wiring at all). The facade returns an
error before the app has started, so an early refresh trigger is a safe no-op.

### 2.2 Watch / hot-reload path

```
Nacos push on dataId
  └─ SDK OnChange (installed by registerWatch, deduped per client+group+dataId)
       └─ listen's OnChange callback                                   watch.go:117
            └─ conf.Refresh → gs.RefreshProperties(ctx)  (returns error before the app starts)
                 └─ App.RefreshProperties(ctx)                            app.go:247
                      ├─ reloads ALL sources: files, env, cmd args, and re-runs every
                      │   spring.config.import entry (→ nacosCtrl.Load again — this is why
                      │   the listener registration must be deduped; pinned by
                      │   TestListenerRegisteredOncePerSource)
                      ├─ merges by priority, validates atomically (no partial update)
                      └─ propagates: ONLY gs.Dync[T] fields hot-reload
```

There is **no per-key change callback**: a push re-fetches the whole dataId (and every other
source), and each `gs.Dync[T]` re-resolves its `${...}` expression. Plain `value` fields keep
their startup value forever. `OnProperty` conditions are startup-only.

The listener is registered **before** the fetch, unconditionally. If `ListenConfig`
were only installed after a successful `GetConfig`, an `optional:` import against a
data id that does not exist yet would return early and never install the listener —
a later publish would never trigger a refresh. This ordering is why `optional:`
imports still hot-reload once the data id appears (starter.go:323). A failed
`ListenConfig` logs one Error and gives up hot-reload for that source, the same
way the file provider does; it is not retried.

### 2.3 Governance rules-push path (moved out)

Governance rule sourcing from Nacos now lives in its own module,
`go-spring.org/starter-governance-nacos` (`spring.governance.source` with its `data-id.<root>` table).

---

## 3. Per-key behavior reference

### 3.1 Import-string grammar

Core grammar (provider.go:74-104): `[optional:]<provider>:<path>` — `optional:` prefix first,
then the provider name, then everything after the first `:` is the path. For `nacos` the path is
`<host>:<port>/<dataId>?<query>` (parsed as a `nacos://` URL, starter.go:149). One dataId
per import entry; list multiple imports space/comma-separated in `spring.config.import`.
When the loaded configuration has the fixed `spring.config.nacos.*` block, the path is
`<dataId>` alone and the shared `Settings` block (cluster `server` list, `tls.*`, `scheme`,
`context-path`, ...) binds flat from that prefix; explicit query values still override it.

| Part / param | Type | Default | Behavior / interactions | Misconfiguration consequence |
|---|---|---|---|---|
| `optional:` | prefix | absent (required) | Prefix of the **whole** source string, before `nacos:`. Skips the source when the dataId is missing **or content is empty** (warn log), letting startup proceed; a fetch failure (unreachable, auth failure, server error) fails startup whether or not `optional:` is set (starter.go:303). | Without it, a missing dataId or a down server aborts startup — usually what you want in prod, wrong for boostrap configs. |
| `host:port` | string | — | **Required.** `host:port`, or a comma-separated address list (same shape as the shared `server` key); the port is validated when the client is created. | Missing or non-numeric port (`nohost/dataId`, `1.2.3.4:x/dataId`) → startup error `create nacos config client ... failed: address ... must be host:port`. |
| `dataId` | string | — | **Required.** Path segment after the first `/`; also drives format inference. | Missing (`...8848` with no path) → startup error `missing data id`. |
| `group` | string | `DEFAULT_GROUP` | Query param (starter.go:166). Nacos group semantics: official docs. | Wrong group → "config not found"; with `optional:` this degrades to a silent skip — verify with the startup `load nacos config success` log. |
| `namespace` | string | empty (public) | Namespace **id**, not name. Part of the client cache key, so different namespaces get different clients. | Name-instead-of-id → empty config (same failure mode as wrong group). |
| `username` / `password` | string | empty | Server auth; also part of the client cache key. | Missing on an auth-enabled server → GetConfig error at startup (`optional:` does not waive it). |
| `format` | string | dataId extension, else `properties` | One of the reader's formats: `properties` / `yaml` / `toml` / `json`. Extension-less dataIds default to properties (starter.go:179). | Content/format mismatch → startup error `parse nacos config ... as <fmt> failed` (pinned by `TestLoadParseErrorPropagates`). |
| `timeoutMs` | uint64 | `5000` | SDK request timeout per source (starter.go:183). Non-numeric rejected at parse. | Too low → flaky startup against a slow Nacos. |

In the legacy URL form there is **no** `endpoint` query param and the authority is a single
`host:port`; the `spring.config.nacos.*` block is how cluster addresses, TLS, and the other
shared `Settings` fields are configured.

### 3.2 Governance property keys (moved out)

Governance rule sourcing from Nacos now lives in its own module,
`go-spring.org/starter-governance-nacos` (`spring.governance.source` with its `data-id.<root>` table).

---

## 4. Verification & fault drills

All drills use the open-API publish from §1 and the log tag `_app_config_nacos`
(tune via `logger.config_nacos.*`).

### 4.1 Cold load

```bash
# before starting: dataId exists with demo.message=hello-v1
go run . 2>&1 | grep config_nacos
# → "load nacos config success" (Info, data_id=gs-config-demo group=DEFAULT_GROUP)
```

### 4.2 Watch push (hot reload)

```bash
curl -fsS -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
     -d 'dataId=gs-config-demo&group=DEFAULT_GROUP&content=demo.message=hello-DRILL'
# within ~seconds the gs.Dync[string] field observes "hello-DRILL", no restart
```

Only `gs.Dync[T]` fields move. Automated form: `cd examples/basic/ && ./check.sh` (docker-gated,
self-asserting, 60 s watchdog).

### 4.3 Governance rules push (moved out)

Governance rule sourcing from Nacos now lives in its own module,
`go-spring.org/starter-governance-nacos` (`spring.governance.source` with its `data-id.<root>` table).

### 4.4 Malformed dataId / source string

| Drill | Outcome |
|---|---|
| `nacos:onlydata` (no `/`) | startup error `missing data id` (parsed as host `onlydata`, no path) |
| `nacos:/app.yaml` (no host) | startup error `missing nacos server address` |
| `nacos:127.0.0.1:8848` (no dataId) | startup error `missing data id` |
| `...?timeoutMs=abc` | startup error `invalid timeoutMs` (parse-time rejection) |
| `spring.config.nacos.*` block + `nacos:127.0.0.1:8848/app` | startup error `invalid nacos data id ...` (block mode takes the data id alone) |
| required import, dataId absent | startup error `get nacos config ... failed` / `is empty` |
| `optional:` + dataId absent or empty | warn log, app starts without those keys |
| `optional:` + fetch failure (server down, auth failure) | startup error `get nacos config ... failed` — `optional:` does not waive it |

### 4.5 Nacos server down

- **At startup, required import** → startup aborts (GetConfig error).
- **At startup, optional import** → startup aborts the same way (GetConfig error): `optional:`
  waives only a missing/empty dataId, never a fetch failure.
- **After startup** → the SDK keeps reconnecting; no refresh fires; `gs.Dync` values hold their
  last good values (stale-config risk — see §5). There is no health indicator or metric for the
  listener state: staleness is only visible as absence of `config_nacos` activity.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Startup: `unsupported provider type nacos` | starter not blank-imported (provider registered in `init()`) | Add `_ "go-spring.org/starter-config-nacos"`. |
| Startup: `missing nacos server address` / `missing data id` | source string lacks `host:port` or the `/dataId` path | Fix `spring.config.import`; grammar is `[optional:]nacos:host:port/dataId?...`. |
| Startup: `create nacos config client ... failed`, port reachable but SDK errors | gRPC port (main+1000, i.e. 9848) not exposed | Expose 8848 **and** 9848 (v2 SDK uses gRPC). |
| Startup: `get nacos config ... failed` with auth-enabled server | missing `username`/`password` query params | Add them; they are also part of the client cache key. |
| App starts but keys are missing, warn `optional config ... (skipped)` | wrong `group`/`namespace` under `optional:` | Correct group / use the namespace **id**; cross-check the Nacos console. |
| Config loads once, never refreshes | listener registration failed (logged) or server restarted and only 8848 was exposed (gRPC re-listen fails) | Check 9848 exposure and SDK logs; field must be `gs.Dync[T]` — plain `value` fields never hot-reload. |
| `parse nacos config ... as yaml failed` | `format` (explicit or inferred from extension) does not match content | Publish matching content or set `format=` explicitly; note extension-less dataIds default to properties. |
| Values stuck after network blip | SDK re-delivers byte-equal config on reconnect → intentional no-op | Publish an actually-changed document; verify with console history. |

---

## 6. Design health + suspects

| Metric | Value |
|---|---|
| Import-string params | 7 (+2 required parts) |
| Quickstart external deps | 1 (Nacos server) |
| "Watch out" entries | 5 (gRPC port, namespace-id, Dync-only, no endpoint/cluster, optional-swallows-wrong-group) |

Suspects (for the audit ledger):

- **Single-server address form**: no cluster list / `endpoint` param; every client is built from
  one `host:port` (starter.go:221). Cluster deployments need an external VIP.
- **Refresh granularity**: one changed dataId triggers a full re-load of *all* sources and
  imports — correct but chatty; the listener dedup is what keeps this safe.
- **No listener liveness signal**: no health indicator/metric; a silently dead listener
  surfaces only as stale config.
- **Example conf carried dead keys**: `spring.nacos.ip-addr` / `spring.nacos.port` used to appear
  in `examples/basic/conf/app.properties` but nothing in this starter binds them (leftovers from a sibling
  starter's convention) → removed.
- **`optional:` swallows wrong-group as skip**: an optional import with a typo'd group looks
  identical to "not published yet" at startup.
