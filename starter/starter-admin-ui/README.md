# starter-admin-ui

[English](README.md) | [中文](README_CN.md)

> A lightweight, self-contained "Spring Boot Admin equivalent" for Go-Spring:
> a small HTML dashboard that polls the `starter-actuator` endpoints of a list
> of application instances and renders their aggregated status.

`starter-admin-ui` self-hosts a dedicated HTTP server (activated by configuring
`spring.admin-ui.addr`; `spring.admin-ui.enabled` defaults to `true` and can
opt out) and runs a background poller that periodically fetches `/health`,
`/readiness`, `/startup`, `/info`, and `/components` from each configured
instance in parallel. The dashboard renders a top summary line and one row per
instance with color-coded status pills (including `DEGRADED`), per-component
readiness breakdown, collapsible declared component catalog, and build metadata.

## Positioning — when to use this

In a Kubernetes deployment, the standard aggregate-monitoring story is
**Prometheus + Grafana** (see `starter/starter-dubbo/examples/observability-stack/`
in this repo, whose `stacks/` include a Grafana stack). That
stack gives you time-series history, alerting, and rich dashboards, and it is
the recommended default. This starter is deliberately narrow in scope; it is
useful when:

- Prometheus/Grafana is unavailable or overkill for the deployment.
- You want a single-page, at-a-glance view of a handful of pods on-prem.
- You are bringing up a new environment and want a quick sanity dashboard
  before wiring up the full observability stack.

This is not a feature-for-feature reimplementation of Spring Boot Admin; it
gives you the equivalent effect (poll actuator, render a status table) using
idiomatic Go — one HTML page, one poller goroutine, zero third-party deps.
See [DECISION.md](DECISION.md) for the reasoning in more depth.

## Installation

```bash
go get go-spring.org/starter-admin-ui
```

## Quick Start

### 1. Import the package

Refer to the [main.go](examples/basic/wiring_test.go/main.go) file.

```go
import _ "go-spring.org/starter-admin-ui"
```

### 2. Configure the dashboard

Add settings to your project's [configuration file](examples/basic/wiring_test.go/conf/app.properties):

```properties
# Setting addr activates the starter (enabled defaults to true and can opt out).
spring.admin-ui.addr=:9280
spring.admin-ui.instances[0]=http://10.0.0.1:9370
spring.admin-ui.instances[1]=http://10.0.0.2:9370
spring.admin-ui.interval=10s
spring.admin-ui.timeout=3s
spring.admin-ui.title=Go-Spring Admin

# Optional incoming auth (token, or username+password). Recommended whenever
# addr binds a non-loopback interface; without it startup logs a warning.
# spring.admin-ui.token=s3cret
# spring.admin-ui.username=admin
# spring.admin-ui.password=pw

# Optional outgoing auth sent when polling guarded starter-actuator instances
# (poll-token, or poll-username+poll-password).
# spring.admin-ui.poll-token=actuator-secret
# spring.admin-ui.poll-username=ops
# spring.admin-ui.poll-password=pw
```

Each `instances[i]` entry is a plain `http`/`https` base URL (embedded URL
credentials are rejected; use `poll-token` or `poll-username`/`poll-password`
instead) — the UI appends `/health`, `/readiness`, `/startup`, `/info`, and
`/components` when polling. If `instances` is empty the dashboard still serves
and shows a "No instances configured" state.

### 3. Open the dashboard

```bash
open http://127.0.0.1:9280/
```

The page auto-refreshes every `spring.admin-ui.interval` via a
`<meta http-equiv="refresh">` tag. There is no CDN or external asset fetch;
the page is a single self-contained HTML document rendered from an embedded
template.

## Endpoints

| Endpoint | Method | Purpose |
| --- | --- | --- |
| `/` | GET | The HTML dashboard: summary line and aggregated status table with color-coded pills (exact root match; unknown paths return 404). |
| `/api/status` | GET | The same snapshot as JSON, for scripts and integrations. |

Example JSON payload:

```json
{
  "polled_at": "2026-07-19T09:45:14Z",
  "instances": [
    {
      "base": "http://10.0.0.1:9370",
      "health": "UP",
      "readiness": "UP",
      "startup": "UP",
      "components": [{ "name": "mysql:orders", "status": "UP" }],
      "catalog": [{ "name": "lock-redis", "kind": "lock", "claims": ["${spring.lock} (backend=redis)"] }],
      "go": "go1.27",
      "module": "examples/basic/wiring_test.go.com/orders",
      "version": "v1.2.3",
      "revision": "deadbeef1234567890abcdef",
      "build_time": "2026-07-19T00:00:00Z"
    }
  ]
}
```

## How it works

- A single background goroutine wakes on `spring.admin-ui.interval`.
- Each tick polls every instance in parallel, and fetches all 5 endpoints per
  instance in parallel, bounded by `spring.admin-ui.timeout` per HTTP call.
- Results are stored atomically as a snapshot behind an `RWMutex`; the HTTP
  handler renders that snapshot without ever blocking on live polls, so page
  loads stay fast regardless of instance health.
- Unreachable or mis-authenticated instances show up as `DOWN` with the
  underlying error (e.g. `HTTP 401` or `connection refused`), never breaking
  the dashboard.
- `/readiness` legitimately returns `503` when a critical component is down or
  draining, and `200` with `DEGRADED` when an optional component is down; the
  poller preserves the body and renders the matching status pill.

## Graceful shutdown

The starter participates in the framework's server lifecycle: `Stop()` cancels
the poller context immediately (aborting any in-flight poll requests), waits
for the poller goroutine to exit, then calls `http.Server.Shutdown`. It has no
`PreStop` hook — the dashboard is an operator tool, not a probe target, so
there is nothing to flip on drain.

## Configuration

| Property | Default | Description |
| --- | --- | --- |
| `spring.admin-ui.enabled` | `true` | Opt-out switch. Setting `false` disables the server even when `addr` is configured. |
| `spring.admin-ui.addr` | *(none — required)* | Listen address; setting it activates the admin-ui server. Distinct from the main HTTP server (`:9090`), the actuator (`:9370`), and pprof (`:9981`). |
| `spring.admin-ui.token` | *(empty)* | When set, requires `Authorization: Bearer <token>` on every incoming request. Takes precedence over `username`/`password`. |
| `spring.admin-ui.username` / `spring.admin-ui.password` | *(empty)* | When both set, require HTTP Basic auth on incoming requests (setting only one fails validation). Without any credentials on a non-loopback addr, startup logs a warning. |
| `spring.admin-ui.poll-token` | *(empty)* | Optional Bearer token sent to polled actuator instances (`Authorization: Bearer <poll-token>`). Takes precedence over `poll-username`/`poll-password`. |
| `spring.admin-ui.poll-username` / `spring.admin-ui.poll-password` | *(empty)* | Optional HTTP Basic credentials sent to polled actuator instances (setting only one fails validation). |
| `spring.admin-ui.instances` | *(empty)* | Indexed / comma-separated list of `http`/`https` actuator base URLs to poll (no embedded URL credentials). |
| `spring.admin-ui.interval` | `10s` | Poll cadence (must be `> 0`); also drives the page's auto-refresh. |
| `spring.admin-ui.timeout` | `3s` | Per-request HTTP timeout when polling one endpoint on one instance (must be `> 0`). |
| `spring.admin-ui.title` | `Go-Spring Admin` | Dashboard title. Handy for labelling per-environment dashboards. |

## Design Notes

* **The instance list is static.** There is no discovery integration — the target
  set is `spring.admin-ui.instances`, aimed at a known small fleet (on-prem /
  bring-up), not fleet-wide scanning.
* **It serves during startup.** Like the actuator it does not block on the ready
  signal, so operators can watch the aggregate transition.
* **Each sweep is capped at the poll interval,** so a wedged instance can never
  let consecutive sweeps overlap.
* **Partial failure is rendered, not raised.** `/info` and `/components` failures
  are ignored; probe endpoints accept `200` and `503` status bodies and surface
  unexpected codes (such as `401` or `404`) as row errors. A broken target never
  breaks the dashboard.
* **Refresh floor and stable order.** A sub-second `interval` is clamped to the
  HTML meta-refresh minimum of 1s, and rows are sorted by base URL so the table
  does not shuffle between refreshes.

## License

This project is licensed under the Apache License 2.0.
