# starter-config-apollo Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `starter_test.go`), the gs core
(`spring/conf/provider/provider.go`, `spring/gs/internal/gs_conf/conf.go`,
`spring/gs/internal/gs_app/app.go`) and the runnable [examples/basic/](examples/basic/) with its
`check.sh` smoke script. **Apollo's own semantics (namespaces, clusters, meta server,
portal workflows, access keys) are the [Apollo documentation](https://www.apolloconfig.com/#/en/design/apollo-introduction)** —
everything below is go-spring's increment.

**Activation**: a blank import registers the `apollo` config provider
(`starter.go`). The starter does nothing until an `apollo:` entry appears in
`spring.config.import`; there is no `enabled` key, no property prefix, and no injectable
bean.

---

## 1. Complete worked project

A realistic service that cold-loads a namespace from Apollo, hot-reloads a `gs.Dync`
field on portal publish, and exposes the value over HTTP for verification. It is
isomorphic to the smoke-tested [examples/basic/](examples/basic/) (mock Apollo service + cold-load
and hot-reload asserts), extended with a real Apollo server and an HTTP probe. File tree:

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
```

**go.mod** (module deps that matter):

```
require (
    github.com/apolloconfig/agollo/v4 v4.4.0   // pulled in by the starter
    go-spring.org/spring          v1.3.x
    go-spring.org/starter-echo    latest        // any server starter works
    go-spring.org/starter-config-apollo latest
)
```

**main.go**:

```go
package main

import (
    "net/http"

    "github.com/labstack/echo/v4"
    "go-spring.org/spring/gs"
    StarterEcho "go-spring.org/starter-echo"
    _ "go-spring.org/starter-config-apollo" // registers the "apollo" provider
)

// Demo holds a hot-reloadable property sourced from Apollo.
// The value tag is a TOP-LEVEL absolute key: `${demo.message:=none}` binds the
// flattened key `demo.message` wherever it was imported from, with fallback "none".
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}

func init() {
    demo := gs.Provide(&Demo{}).As[gs.Rooter]()

    // starter-echo is a plain library: export the gs.Server, gated on the
    // address; NewServer receives the Demo bean through the container.
    gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.echo.server}"))).
        As[gs.Server]().Condition(gs.OnProperty("spring.echo.server.addr"))

// NewServer builds the echo server from ${spring.echo.server} and mounts routes.
func NewServer(cfg StarterEcho.Config, demo *Demo) (*StarterEcho.Server, error) {
    return StarterEcho.NewServer(cfg, func(e *echo.Echo) {
            // Reading .Value() always returns the latest refreshed value.
            e.GET("/message", func(c echo.Context) error {
                return c.JSON(http.StatusOK, map[string]string{
                    "message": demo.Interface().(*Demo).Message.Value(),
                })
            })
    })
}
}

func main() { gs.Run() }
```

**conf/app.properties** — the complete, commented surface actually used:

```properties
# Import one Apollo namespace. Grammar (see §3): every parameter lives in the
# import string, NOT in a property prefix.
#   optional:                 empty/missing namespace is skipped, not fatal
#   apollo:                   provider name registered by the starter
#   127.0.0.1:8080            Apollo meta/config server address (host:port)
#   /application              exactly ONE namespace per import entry
#   ?appId=demo&cluster=default&secret=...&format=properties
#
# Multiple entries: comma-separated; later entries override earlier ones on key
# collision (same rule as file imports, conf.go).
spring.config.import=optional:apollo:127.0.0.1:8080/application?appId=demo&format=properties

# Server for the verification probe (port must be explicit — no defaults).
spring.echo.server.addr=:8002
```

**Prerequisites** (one external system): an Apollo config service reachable at the
address in the import string, with app `demo`, cluster `default`, namespace
`application` published. Quickest local stack is Apollo's official
[Quick Start docker-compose](https://www.apolloconfig.com/#/en/deployment/quick-start-docker);
for CI or offline work the starter's own examples/basic/ embeds a mock Apollo service
(`main.go`) that serves the endpoints agollo drives — `/services/config`,
`/configfiles/json/{appId}/{cluster}/{namespace}` (cold load),
`/notifications/v2` (the long poll) and `/configs/{appId}/{cluster}/{namespace}`
(the post-notification re-fetch) — so it exercises cold load *and* hot reload
with no docker.

**Verify (cold load)**:

```bash
go run . &
curl -s :8002/message            # {"message":"hello-from-apollo"} (or your published value)
grep 'loaded apollo namespace' <log stream>   # msg="loaded apollo namespace" namespace=.. keys=N
```

**Verify (hot reload)**: in the Apollo portal, change `demo.message` in the
`application` namespace and publish; within agollo's notification long-poll interval
the refresh fires without a restart:

```bash
curl -s :8002/message            # new value, process untouched
```

The examples/basic/'s own smoke gate (same shape as `examples/basic/check.sh`):

```bash
cd examples/basic/ && ./check.sh && echo SMOKE-OK   # asserts "Apollo cold-load OK:" and "hot-reload observed:" in output
```

---

## 2. Assembly & timing

### 2.1 When imports resolve — pre-bean, and why that matters

`spring.config.import` is processed while gs loads application properties, i.e. in
step 2 of `App.Start` (`gs_app/app.go`), **before** the IoC container is wired:

```
blank-import starter-config-apollo
  └─ init(): conf.RegisterProvider("apollo", newApolloCtrl())   starter.go
gs.Run() → App.Start()
  ├─ 1. mount the gs.RefreshProperties / gs.AppStarted facade targets
  ├─ 2. app.p.Refresh() — load app.properties, expand spring.config.import      gs_conf/conf.go
  │       └─ conf.Load(source) → prefix-split [optional:]<provider>:<path>      provider.go
  │             └─ apolloCtrl.Load(optional, path)                               starter.go
  │                   ├─ parseSource → url.Parse("apollo://"+path)              starter.go
  │                   ├─ clientFor → agollo.StartWithConfig (one per tuple)     starter.go
  │                   ├─ registerListener (BEFORE the fetch — "a later change
  │                   │   is never missed", starter.go)                     starter.go
  │                   └─ GetConfigContent → reader.Read(format) → flatten       starter.go
  ├─ 3. initLog
  ├─ 4. wire IoC container
  ├─ 5. Runners, 6. Servers → readiness
```

This ordering is load-bearing: because Apollo keys land in the property layers
*before* bean binding, **plain `value:` fields bind Apollo keys as if they were local
file keys** — no special casing anywhere downstream. The cost: a required
(`non-optional`) import that fails (empty namespace, bad format, unreachable server)
aborts startup at step 2, before any bean exists — which is exactly the fail-fast
contract. It also means `spring.config.import` is read **once per Refresh**: a
listener firing re-runs the whole pipeline (see 2.2).

Import nesting: only one level is processed — a `spring.config.import` declared
*inside* an imported source is silently ignored (`gs_conf/conf.go`). Source
strings support `${...}` placeholder resolution before loading (`conf.go`), so
`apollo:${APOLLO_ADDR:=127.0.0.1:8080}/application?appId=demo` is valid and is the
supported way to keep addresses out of the file. Deduplication of identical import
entries happens before load (`conf.go`).

### 2.2 The watch / hot-reload path

agollo runs its own config-change notification long-poll (`/notifications/v2`, see
[Apollo's config design](https://www.apolloconfig.com/#/en/design/apollo-design)).
The starter bridges those events into gs's refresh chain. Only OnChange
(content actually differs) triggers a refresh; agollo also dispatches
OnNewestChange on every config fetch, which the listener intentionally
ignores to avoid double-firing a full refresh per publish:

```
Apollo publish → agollo long-poll fires ChangeEvent / FullChangeEvent
  → apolloListener.OnChange (OnNewestChange is a no-op)         starter.go
    → apolloCtrl.TriggerRefresh                                 starter.go
      → gs.RefreshProperties(ctx)                                  gs_app/app.go
        → App.RefreshProperties: guard "app not started yet", then
          reload ALL sources (files, env, cmd args, every import), merge by
          layer priority, propagate to the container             gs_app/app.go
            → all gs.Dync[T] fields update atomically
```

Two properties of this path worth knowing:

- **No-op before start.** Events arriving before the app has started hit a
  `gs.RefreshProperties(ctx)` that returns an error and are dropped harmlessly
  (pinned by `TestListenerChangeFiresRefresh`, `starter_test.go`) — the
  initial load already captured the state (`starter.go`).
- **Whole-app refresh, not per-namespace.** One changed key triggers a reload of
  *every* source, so a Dync field backed by a local file also re-reads. Only
  `gs.Dync[T]` re-binds; plain `value:` fields are startup-only (no per-key callback
  exists in gs). Listener registration is deduplicated per source
  (`TestListenerRegisteredOncePerSource`, `starter_test.go`), so the repeated
  Loads from refreshes never stack listeners.

### 2.3 One cold load, layer by layer

`optional:apollo:127.0.0.1:8080/application?appId=demo`:

1. `conf.Load` strips `optional:` → `optional=true`; splits on the first `:` →
   provider `apollo`, path `127.0.0.1:8080/application?appId=demo` (`provider.go`).
2. `parseSource` prepends `apollo://` and `url.Parse`s: host, path-namespace, query
   params; fills defaults cluster=`default`, format from namespace extension else
   `properties` (`starter.go`).
3. `clientFor` builds a cache key `server|appId|cluster|secret|namespace`; on miss,
   `agollo.StartWithConfig` creates a client with `IsBackupConfig: false` (no local
   cache file) pointed at `http://<server>` (`starter.go`). The scheme is fixed: the
   import string contributes only the host, and agollo v4.4.0 has no certificate options
   — when its URL scheme is `https` it sets `InsecureSkipVerify` itself
   (`protocol/http/request.go`) — so the starter offers no https and exposes no TLS key.
4. The change listener is registered, then `GetConfigContent` fetches the namespace
   content; empty content + optional → warn and skip; empty + required → error
   (`starter.go`).
5. `reader.Read(format, content)` parses, `flatten.Flatten` flattens nested formats
   into dotted keys, and the map joins the layered storage as an app-level source
   (`starter.go`, `gs_conf/conf.go`).

---

## 3. Per-key behavior reference

### 3.1 Import-string grammar

Form (`provider.go` core grammar, `starter.go` apollo specifics):

```
[optional:]apollo:<host>[:<port>]/<namespace>?appId=<id>[&cluster=<c>][&secret=<s>][&format=<f>]
```

`spring.config.import` accepts a comma-separated list; imports resolve in order and
later entries override earlier ones on key collision.

| Part | Type | Default | Behavior / interactions | Misconfiguration consequence |
|------|------|---------|-------------------------|------------------------------|
| `optional:` | flag | absent | Empty *or never-synced* namespace logs a warn (`optional apollo namespace %s is empty (skipped)`, `starter.go`) and contributes no keys. | Without it, an empty/missing namespace is a startup error — intended fail-fast, surprising if the namespace is created later. |
| `apollo` | name | — | Provider key registered by the starter's `init`. | Typo → `unsupported provider type ...` at startup (`provider.go`). |
| host[:port] | string | — | Apollo meta/config server; passed to agollo as `http://<host>` — plain HTTP, no TLS key (§2.3). Placeholders (`${APOLLO_ADDR}`) resolve first. | Missing (source starts with `/`) → `missing apollo server address in ...` (`starter.go`). Wrong address → agollo fetch failure at startup (required) or silent skip (optional). |
| namespace | string | — | Exactly ONE namespace per import entry. Its file extension drives the default format. | Missing → `missing namespace in ...` (`starter.go`). Asking for a non-public namespace without `secret` yields empty content → depends on `optional:`. |
| `appId` | string | — | Required, no default. | Missing → `missing appId in ...` (`starter.go`). |
| `cluster` | string | `default` | Part of the client cache key — same appId+namespace in two clusters are two clients/two imports, no dedup. | Typo silently reads a different (possibly empty) cluster; combined with `optional:` this fails *quietly*. |
| `secret` | string | empty | Access key for protected namespaces. ⚠ Lands in the import string and thus in config files/logs of the loading layer. | Missing/wrong for a protected namespace → empty content → required-import startup error or optional-import skip. |
| `format` | string | namespace extension, else `properties` | Explicit parser override (`properties`/`yaml`/`yml`/`json`/`toml`, whatever `reader.Read` supports). Pinned by `TestParseSourceFormatOverride`. | Wrong format for the actual content → `parse apollo namespace %s as %s failed` (`starter.go`); startup error even when `optional:` (a parse failure is never optional). |

Supported formats are those of `spring/conf/reader`; unknown values error inside
`reader.Read`.

### 3.2 Property keys

The starter module itself binds **zero** property keys — there is no `apollo.*`
prefix, no `enabled` switch, no client-pool config; the only `value:` tag in the
module tree is the examples/basic/'s demonstration field:

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `spring.config.import` | list | empty | Declared in `app.properties`/profile files; comma-separated; one level deep only; placeholder-resolvable. Drives the entire starter. | Absent → starter fully inactive. Nested import inside an Apollo namespace silently ignored. |
| `demo.message` (examples/basic/) | string | `none` | Example-only: a top-level absolute key flattened from the namespace content `demo.message`. Illustrates Dync binding. | — |

Keys imported from a namespace are **top-level absolute keys** — a namespace entry
`demo.message=hi` binds `${demo.message}` directly; there is no instance prefixing,
and (per the no-relaxed-binding rule) the match is exact.

---

## 4. Verification & fault drills

All drills assume the §1 project against a real Apollo (or the examples/basic/'s mock for
drills 4.1/4.2).

### 4.1 Cold load

```bash
go run . &
curl -s :8002/message                          # published value
grep -E 'loaded apollo namespace' <log>        # msg= with namespace=.. keys=N (N = flattened key count)
cd examples/basic/ && ./check.sh                       # CI gate: cold-load + hot-reload markers
```

The examples/basic/ is self-contained: it starts the mock Apollo on `127.0.0.1:18080`, imports
`optional:apollo:127.0.0.1:18080/application?appId=demo&format=properties`, and exits
non-zero unless `demo.message` cold-loads as `hello-from-apollo` and then hot-reloads
to the value the examples/basic/ itself publishes (`main.go`). The mock's `/notifications/v2`
holds each long poll until its notification id advances, so the
publish → notify → re-fetch → refresh chain is the same one drill 4.2 rides on.

### 4.2 Watch push (hot reload, no restart)

1. With the app running, `curl -s :8002/message` → note the value.
2. In the Apollo portal, change `demo.message`, publish.
3. Within the notification long-poll interval, re-run the curl → new value; the
   process was never restarted. The refresh re-loads *all* sources (§2.2), so a Dync
   field backed by a local file picks up file edits made in the same window too.
4. Counter-check: a plain (non-Dync) `value:` field does NOT move — startup-only
   binding.

### 4.3 Malformed namespace / format

```properties
spring.config.import=apollo:127.0.0.1:8080/app.json?appId=demo
```

Publish non-JSON content in `app.json` → startup fails with
`parse apollo namespace app.json as json failed` (`TestLoadParseErrorPropagates`,
`starter_test.go`). Note `optional:` does NOT soften a parse error — only an
empty/missing namespace is optional (`starter.go`).

### 4.4 Optional vs required entries

- Required, namespace missing/empty: startup aborts with `apollo namespace %s is empty`.
- Same source with `optional:`: warn line `optional apollo namespace ... is empty
  (skipped)` and startup proceeds with the field's `:=` default (`none` in the demo) —
  pinned by `TestLoadOptionalSkipsOnMissingNamespace` (`starter_test.go`).
- Grammar errors (missing appId / host / namespace) fail regardless of `optional:`
  (`TestParseSourceMissingAppID`).

### 4.5 Apollo server down

- **At startup, required import**: agollo client creation/fetch fails → startup error
  (`create apollo client for ... failed` / empty-namespace error). This is the
  fail-fast contract; there is no retry loop in the starter.
- **At runtime**: agollo retries on its own schedule (its logs, not gs's); gs-side
  the symptom is simply *stale config* — Dync values stop moving. There is no health
  indicator, no metric, no gs log line for a lost connection (see §6). When the
  server returns, the next successful poll fires the listener and values catch up.
- `IsBackupConfig: false` (`starter.go`) means no local cache file bridges the
  outage across restarts: restart during an outage with a required import fails.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| `unsupported provider type apollo` at startup | starter not blank-imported | Add `_ "go-spring.org/starter-config-apollo"`. |
| `missing appId in ...` / `missing namespace in ...` / `missing apollo server address` | import-string grammar error | Fix the source string; see §3.1 grammar. |
| Startup fails `apollo namespace X is empty` | namespace absent, not yet published, or protected without `secret` | Publish the namespace / add `secret`, or mark the entry `optional:` if late creation is expected. |
| Startup fails `parse apollo namespace X as Y failed` | `format` (or namespace extension) doesn't match content | Fix `format=` or the namespace name; `optional:` does not cover parse errors. |
| Field stays at `:=` default, log shows `optional ... empty (skipped)` | wrong cluster/appId pointing at an empty namespace (typo) with `optional:` | Verify appId/cluster; a quiet skip is the failure mode of a typo under `optional:`. |
| Hot reload doesn't arrive | (a) field is not `gs.Dync[T]`; (b) agollo long-poll not reaching the server; (c) event fired pre-wiring | Only Dync refreshes; check agollo's own logs for poll errors; pre-wiring events are intentionally dropped (§2.2). |
| Wrong values win over local file | import-layer precedence: later imports override earlier; app file vs import layering per `gs_conf/conf.go` | Reorder import entries / rename colliding keys. |
| Restart fails while Apollo is down (required import) | no local backup (`IsBackupConfig: false`) | Restore Apollo, or run `optional:` + local defaults for degraded-boot. |
| Values from second namespace missing | one namespace per import entry | Add another comma-separated import entry. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys (source params + properties) | 5 source params + 1 property (`spring.config.import`) |
| Required | 3 source params (host, namespace, appId) |
| Quickstart external deps | 1 (Apollo; the examples/basic/'s mock removes it) |
| "Watch out" entries | 5 (secret in file, quiet optional skip, parse-never-optional, whole-app refresh, no backup config) |

Design suspects (kept from the previous edition, extended):

- Secret in the import string lands in config files — unlike vault (token-file, env),
  there is no out-of-band credential path; only placeholder indirection
  (`${APOLLO_SECRET}`) is available → candidate env-var fallback.
- No governance `Source` integration (nacos/etcd have one) → feature gap if governance
  rules should live in Apollo.
- No health indicator / metric / dedicated log tag for the agollo connection: a dead
  server at runtime is invisible to gs observability (only stale config).
- One agollo client per (server, appId, cluster, secret, namespace) tuple
  (`starter.go`) — many namespaces means many long-poll connections; agollo
  itself supports multi-namespace clients → candidate consolidation.
- `optional:` semantics conflate "not synced yet" with "legitimately empty" — a
  namespace published *empty* is indistinguishable from a wrong appId/cluster typo.
- Hot-reload refreshes the entire property set on every namespace change (any key,
  any source) — coarse but simple; fine at low change rates, worth watching.
