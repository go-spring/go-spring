# starter-admin-ui Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, and the embedded HTML template) and
the runnable, self-asserting [examples/basic/](examples/basic/) (`examples/basic/check.sh`, zero external
dependencies — it stands up two fake actuator instances itself). Actuator endpoint semantics
belong to starter-actuator — only the dashboard server wiring is covered here.

**Activation**: blank import; the bean condition checks only
`spring.admin-ui.addr` (no default — opt-in listen address), matching the
`starter-actuator` contract. Not configuring `addr` means no admin-ui server bean
at all; there is no `enabled` switch.

**Auth**:
- **Incoming (dashboard access)**: `spring.admin-ui.token` (Bearer) or
  `spring.admin-ui.username` + `spring.admin-ui.password` (HTTP Basic), via
  `cloud/security.Guard`. Setting only one of `username`/`password` fails validation at
  startup. When no credentials are configured and `addr` binds a non-loopback interface,
  startup logs a WARN.
- **Outgoing (polling guarded actuators)**: optional `spring.admin-ui.poll-token` (Bearer)
  or `spring.admin-ui.poll-username` + `spring.admin-ui.poll-password` (HTTP Basic),
  matching `starter-actuator`'s auth contract.

---

## 1. Complete worked project

A process that serves the aggregated dashboard for two actuator instances. File tree
(isomorphic to `examples/basic/`):

```
demo/
├── go.mod
├── main.go
└── conf/
    └── app.properties
```

**go.mod** (deps that matter):

```
require (
    go-spring.org/spring             v1.3.x
    go-spring.org/starter-admin-ui   latest
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-admin-ui"
)

func main() { gs.Run() }
```

That is the whole application: the starter's `init()` declares `starter.Component("admin-ui", ...)`
and registers `NewServer` as bean `admin-ui`, binding `${spring.admin-ui}` into `Config`
and exporting `gs.Server`.

**conf/app.properties** — complete, commented surface (from the examples/basic/):

```properties
# Listen address — REQUIRED to activate; removing it turns the server off (no
# enabled switch). Distinct from the main HTTP server (:9090), the
# actuator (:9370), and pprof (:9981), so all four can coexist in one process.
spring.admin-ui.addr=:9280

# Optional shared tls block, applied to both the dashboard listener and
# polling. When enabled the dashboard serves HTTPS (cert-file/key-file
# required); polling verifies https instances with ca-file.
# spring.admin-ui.tls.enabled=false
# spring.admin-ui.tls.cert-file=
# spring.admin-ui.tls.key-file=
# spring.admin-ui.tls.ca-file=

# Optional dashboard auth (cloud/security.Guard): Bearer token, or HTTP Basic
# (username + password). Without either on a non-loopback addr, startup logs a
# warning. The examples/basic/ uses a token.
spring.admin-ui.token=example-token

# Optional outgoing auth sent to guarded actuator instances:
# spring.admin-ui.poll-token=actuator-token
# spring.admin-ui.poll-username=ops
# spring.admin-ui.poll-password=pw

# Actuator base URLs the UI polls (indexed form; comma-separated also works).
# The UI appends /healthz, /readyz, /startupz, /info, /components itself.
spring.admin-ui.instances[0]=http://127.0.0.1:19371
spring.admin-ui.instances[1]=http://127.0.0.1:19372

# Poll cadence and per-request timeout (both must be > 0). The page also
# auto-refreshes at this cadence via <meta http-equiv="refresh">.
spring.admin-ui.interval=1s
spring.admin-ui.timeout=500ms

# Page title — label the dashboard per environment.
spring.admin-ui.title=Go-Spring Admin
```

**Verify** (isomorphic to `examples/basic/main.go runTest`):

```bash
go run . -manual &
curl -s -H "Authorization: Bearer example-token" http://127.0.0.1:9280/ | grep -E '19371|19372|pill up'
curl -s -H "Authorization: Bearer example-token" http://127.0.0.1:9280/api/status | python3 -m json.tool
```

Kill one fake actuator (`lsof -ti:19371 | xargs kill`) and watch its row flip to a red
DOWN pill with the error message within one `interval`.

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-admin-ui
  └─ init():
       - starter.Component("admin-ui", Kind("admin-ui"), Claims("${spring.admin-ui}", ""), Config[Config]())
       - gs.Provide(NewServer, gs.TagArg("${spring.admin-ui}")).Name("admin-ui")
           .Condition(OnProperty("spring.admin-ui.addr"))
           .As[gs.Server]()

gs.Run()
  ├─ config bind & Validate(): ${spring.admin-ui} → Config (expr + Validate() fail fast)
  ├─ NewServer(cfg): builds shared http.Client (clones http.DefaultTransport to keep proxy support, MaxIdleConnsPerHost=5 for connection reuse; adds client TLS when tls.enabled)
  ├─ Server.Run(ctx, sig):
  │    1. net.Listen(addr)            — port conflict fails fast before readiness barrier; wrapped in tls.NewListener when tls.enabled
  │    2. pollCtx, cancel := WithCancel(ctx)
  │    3. newHandler(ctx): GET /{$} and GET /api/status, wrapped by security.Guard;
  │       WARN when unguarded on non-loopback addr
  │    4. <-sig.TriggerAndWait()      — like every gs.Server, serves only after the
  │                                     readiness barrier
  │    5. s.refresh(seedCtx)          — synchronous seed poll bounded by Timeout; after
  │                                     the barrier, so an unreachable instance never
  │                                     delays the app's readiness
  │    6. go pollLoop(pollCtx); Serve
  ├─ steady state: one poller goroutine; handlers read the last snapshot under RWMutex
  └─ SIGTERM: Stop(ctx) → cancel pollCtx (aborts in-flight polls) → wait <-done → http.Server.Shutdown(ctx)
```

### 2.2 One poll cycle (refresh → pollOne)

1. Ticker fires every `interval` (`> 0`, enforced at bind time).
2. `refresh` polls **all instances in parallel**.
3. Per instance, `pollOne` issues **five independent GETs in parallel**:
   - `/healthz` (probe: accepts `200`/`503`; failure sets `Health=DOWN` + `Error`)
   - `/readyz` (probe: accepts `200`/`503`; extracts `components` map sorted by name; supports `UP`, `DEGRADED`, `DOWN`, `OUT_OF_SERVICE`)
   - `/startupz` (probe: accepts `200`/`503`)
   - `/info` (2xx best-effort; reads `go`, `module.path`/`version`, and `vcs["vcs.revision"]`/`vcs["vcs.time"]`)
   - `/components` (2xx best-effort; reads declared `starter.Component` catalog sorted by name)
   Each response body is capped at 1 MiB. Unexpected status codes on probe endpoints (e.g.
   `401` from a guarded actuator) are surfaced directly as `HTTP 401 from ...` rather than
   falling back to `UNKNOWN`.
4. Results are sorted by base URL (stable table order), stored atomically under `RWMutex`.
5. `GET /` and `GET /api/status` copy the snapshot under `RLock` and render without blocking.

### 2.3 Shutdown walk

`Stop(ctx)`: calls `stopCancel()` to cancel `pollCtx` and immediately abort any in-flight
poll requests, waits for `<-done` (bounded by `ctx`), then calls `http.Server.Shutdown(ctx)`
to drain in-flight dashboard requests.

---

## 3. Per-key behavior reference

Bound from the `spring.admin-ui` tree (`schema.json` is auto-checked by `gs-schema`).

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `addr` | string | none (required) | **Activation key** (`$ != ''`). Distinct from main (:9090), actuator (:9370), pprof (:9981). | Unset → no server bean. Port clash fails fast at listen; non-loopback without auth logs WARN. |
| `tls.*` | shared block | `enabled=false` | Used on both sides: `enabled=true` serves the dashboard over HTTPS (`cert-file`/`key-file` required); polling verifies https instances with `ca-file`/`server-name`/`insecure-skip-verify` (a configured cert/key is also presented as the client certificate). | `enabled=true` without a cert or with unreadable files → startup fails (`admin-ui: tls`). |
| `token` | string | `""` | Incoming `Authorization: Bearer <token>`; takes precedence over `username`/`password`. | Unset on non-loopback addr → WARN logged; dashboard readable unauthenticated. |
| `username` / `password` | string | `""` | Incoming HTTP Basic auth (`WWW-Authenticate` challenge on failure). | Only one set → startup fails (`Config.Validate`). |
| `poll-token` | string | `""` | Outgoing `Authorization: Bearer <poll-token>` sent to polled instances; takes precedence over `poll-username`/`poll-password`. | Mismatch → target returns `HTTP 401`, shown inline as row error. |
| `poll-username` / `poll-password` | string | `""` | Outgoing HTTP Basic credentials sent to polled instances. | Only one set → startup fails (`Config.Validate`). |
| `instances` | []string | empty | Actuator base URLs (`http`/`https`, host required, no embedded credentials). Empty is allowed (renders empty state). ⚠ Static: no discovery. | Invalid URL, missing scheme, or embedded `user:pass@` → startup fails (`Config.Validate`). Unreachable host → DOWN row with error text. |
| `interval` | duration | `10s` | Poll cadence (`> 0`); also drives `<meta refresh>` (floor 1s). | `<= 0` → bind fails. Very low + many instances ⇒ `5N/interval` req/s. |
| `timeout` | duration | `3s` | Per-endpoint HTTP timeout (`> 0`); all 5 endpoints per instance run concurrently. | `<= 0` → bind fails. Too low ⇒ flapping on slow actuators. |
| `title` | string | `Go-Spring Admin` | Rendered in `<title>` and header. | Cosmetic only. |

---

## 4. Verification & fault drills

### 4.1 Dashboard renders (matches examples/basic/ `runTest`)

```bash
body=$(curl -s -H "Authorization: Bearer example-token" http://127.0.0.1:9280/)
echo "$body" | grep -c 'pill up'          # >= 2
echo "$body" | grep 'redis:alpha'         # per-component readiness rows
echo "$body" | grep 'rev: deadbeef'       # short vcs revision
```

### 4.2 JSON polling endpoint

```bash
curl -s -H "Authorization: Bearer example-token" http://127.0.0.1:9280/api/status
```

### 4.3 Instance-down & auth-error drills

- Kill one target (`lsof -ti:19371 | xargs kill`): within one `interval`, the row turns red
  (`row-down`, `DOWN` pill) with the connection error and top summary updates.
- Enable `spring.actuator.token` on a target without setting `spring.admin-ui.poll-token`:
  the row shows `DOWN` with `error: HTTP 401 from ...`; setting `poll-token` restores `UP`.

### 4.4 Partial-failure & degradation drills

- `503 {"status":"OUT_OF_SERVICE"}` renders the orange `OUT_OF_SERVICE` pill.
- `200 {"status":"DEGRADED","components":...}` renders the amber `DEGRADED` pill, highlights
  the row (`row-degraded`), and updates the header summary counter.
- Empty `instances` degrades cleanly to the "No instances configured" empty state.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Startup fails on `instances[i]` | Missing `http://`/`https://` scheme, empty entry, or `user:pass@` embedded in URL | Use plain `http(s)://host:port` and move credentials to `poll-token` or `poll-username`/`poll-password`. |
| Startup fails on `interval` / `timeout` | Value `<= 0` rejected by `expr:"int($) > 0"` | Set a positive duration (e.g. `10s` / `3s`). |
| Rows DOWN with `HTTP 401` | Target actuator requires auth | Set `spring.admin-ui.poll-token` or `poll-username`/`poll-password`. |
| Rows DOWN with `connection refused` | Wrong port — actuator runs on `:9370`, not the main app port | Point `instances` at the actuator management port. |
| Startup fails: `failed to listen` | Port conflict | Change `addr`, or remove `addr` to turn admin-ui off. |
| Components column shows "—" | Target `/readyz` has no `components` map | Expected when no health indicators are registered. |
| Declared components collapsed | Rendered inside native `<details>` to keep rows compact | Click `<N> components` to expand. |
