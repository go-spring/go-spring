# starter-asynq Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `client.go`, `driver.go`, `config.go`,
`health/health.go`) and the runnable [examples/basic/wiring_test.go/](examples/basic/wiring_test.go/) (docker-gated smoke: `examples/basic/wiring_test.go/check.sh`).
**Asynq's own semantics — task types, retries, scheduling, queues, the Inspector — are
[asynq's documentation](https://github.com/hibiken/asynq)**; everything below is go-spring's
increment (assembly, observability, health).

**Activation**: any `spring.asynq.<name>` subtree (`gs.OnProperty("spring.asynq")` is a prefix
check, starter.go:36). The prefix names the implementation, so every entry is an
instance and is bound directly (`conf.BindEach`); there is no `backend`
discriminator. One instance always yields a producer
`*Client`; a worker `*Server` exists only when `<name>.server.enabled=true` (default off —
a long-running worker is an opt-in). Multi-instance: each
`spring.asynq.<name>` entry is an independent Redis-backed queue.

---

## 1. Complete worked project

One instance playing both roles: the producer enqueues a `examples/basic/wiring_test.go:greet` task, the worker
(enabled in config) runs it and the process self-terminates on the asserted round trip —
exactly the shape of [examples/basic/wiring_test.go/main.go](examples/basic/wiring_test.go/main.go). File tree:

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
└── docker-compose.yml          # redis:7
```

**go.mod** (module deps that matter — see `examples/basic/wiring_test.go/go.mod`):

```
module demo

require (
    github.com/hibiken/asynq    latest
    go-spring.org/spring        v1.3.x
    go-spring.org/starter-asynq latest
    go-spring.org/starter-actuator latest   // optional: health endpoint for §4
)
```

**main.go**:

```go
package main

import (
    "context"
    "encoding/json"
    "fmt"
    "time"

    "github.com/hibiken/asynq"
    "go-spring.org/log"
    "go-spring.org/spring/gs"

    "go-spring.org/starter-asynq"
    _ "go-spring.org/starter-actuator"
)

const taskType = "examples/basic/wiring_test.go:greet"

// Service holds the producer and worker beans. The autowire tags are the
// instance name and the derived server bean name ("<name>:server").
type Service struct {
    Client *StarterAsynq.Client `autowire:"a"`
    Server *StarterAsynq.Server `autowire:"a:server"`
}

// completed carries the handler's payload back to the smoke assertion.
var completed = make(chan string, 1)

// Init runs after gs field-injects both beans — the correct seam to register
// handlers before the worker starts consuming (the gs Rooter Init phase runs
// before Runners/servers, see examples/basic/wiring_test.go/main.go:49-55).
func (s *Service) Init() error {
    s.Server.RegisterHandler(taskType, handleGreet)
    return nil
}

func handleGreet(ctx context.Context, task *asynq.Task) error {
    var payload map[string]string
    if err := json.Unmarshal(task.Payload(), &payload); err != nil {
        return err // a returned error enters asynq's retry domain
    }
    completed <- payload["msg"]
    return nil
}

func main() {
    svrBean := gs.Provide(&Service{}).As[gs.Rooter]().Init((*Service).Init)

    go func() {
        time.Sleep(700 * time.Millisecond)
        ctx := context.Background()
        payload, _ := json.Marshal(map[string]string{"msg": "hello asynq"})
        // Use the wrapper's Enqueue — the observed path (§2.3).
        if _, err := svrBean.Interface().(*Service).Client.Enqueue(ctx, asynq.NewTask(taskType, payload), asynq.Queue("default")); err != nil {
            log.Error(ctx, log.TagAppDef, err, "ENQUEUE failed")
        }
        fmt.Println("Asynq round trip OK:", <-completed)
    }()
    gs.Run()
}
```

**conf/app.properties** — the complete, commented surface used above:

```properties
# --- asynq instance "a" (producer + worker share these Redis settings) -------
# The prefix names the implementation; every entry is an instance.
spring.asynq.a.addr=127.0.0.1:6379
spring.asynq.a.db=0
spring.asynq.a.concurrency=4            # worker: max concurrent tasks
# spring.asynq.a.queues=critical:5,default:1   # queue name -> priority weight
# Turn on the worker role for this instance (OFF by default).
spring.asynq.a.server.enabled=true
# spring.asynq.a.shutdown-timeout=8s    # worker drain bound on shutdown

# --- TLS to Redis (shared security block; off here) ---------------------------
# spring.asynq.a.tls.enabled=true
# spring.asynq.a.tls.cert-file=...      # + key-file / ca-file / server-name /
#                                       #   insecure-skip-verify

# --- actuator (health endpoint for §4) ----------------------------------------
spring.actuator.addr=:9370
```

**docker-compose.yml** (copied from `examples/basic/wiring_test.go/docker-compose.yml`):

```yaml
services:
  redis:
    image: redis:7
    ports:
      - "127.0.0.1:6379:6379"
```

**Verify**:

```bash
docker compose up -d
go run .                          # expect: "Asynq round trip OK: hello asynq"
./examples/basic/wiring_test.go/check.sh                # full smoke: compose up, run, assert, tear down
curl -s :9370/healthz | grep asynq   # "asynq:a": UP once Redis answers
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle timeline

```
import starter-asynq
  └─ init: gs.Module(gs.OnProperty("spring.asynq"))               [starter.go:36]
        └─ conf.BindEach("${spring.asynq}", per <name>):
             ├─ expr validation on Config (addr != '' — fail at BIND time)
             ├─ Provide(newClient).Name(<name>).Destroy            [always]
             ├─ if c.Server.Enabled:
             │    Provide(NewServer).Name(<name> ":server").
             │      .As[gs.Server]().Destroy             [worker opt-in]
             └─ unless health=false → Provide(health.Indicator).Name("asynq:"+<name>).
                As[health.Indicator]()
gs.Run()
  ├─ bean wiring: app beans autowire *Client / *Server by instance name
  ├─ ctor newClient (starter.go): resolves RedisConnOpt, then NewClient fixes
  │    the service label (label.ServiceLabel("asynq", addr)) and attaches
  │    the observer; the ctor injects the required *outbound.Runtime (center),
  │    but the asynq client has no resilience seam, so nothing from it applies
  │    — no Init hook
  ├─ ctor NewServer (starter.go): builds asynq.NewServer(connOpt, Config{...})
  │    — no Init hook
  ├─ Rooter Init phase: app Service.Init registers handlers (mux created lazily,
  │  client.go — registration may also happen later, but handlers are
  │  fixed once the worker starts consuming)
  ├─ Runner phase: Server.Run — srv.Start(mux), sig.TriggerAndWait() → ready,
  │    then blocks on <-ctx.Done()
  └─ on SIGTERM: Server.Stop → srv.Shutdown() drains in-flight tasks bounded by
       shutdown-timeout; Destroy also calls Stop; Client.Destroy closes the
       producer (no resilience executor is held)
```

### 2.2 Design rationale cited from source

- **Worker is opt-in** (`server.enabled` default false): "a long-running worker is an opt-in...
  most processes only enqueue" (starter.go:33-35; starter/DESIGN.md convention).
- **`Run` uses `Start` + wait-on-ctx, never `asynq.Server.Run`**: asynq's helper installs its
  own signal handler which "would race gs's graceful-shutdown signal handling" (client.go:149-161).
  Signal handling stays in gs.
- **Handler errors/panics are asynq's domain**: the server deliberately installs no
  ErrorHandler/recover wrapper — "errors and panics inside a handler are asynq's to recover
  and retry... we keep our own reporting out of the hot path" (starter.go:120-123).
- **Health probes via a fresh Inspector per check**, so it "verifies reachability without
  coupling to the producer/worker lifecycle" (health/health.go:26-32).

### 2.3 One task, layer by layer (enqueue → run)

1. App calls the **wrapper's** `Client.Enqueue(ctx, task, opts...)` (client.go:77-91). Do not
   call the promoted `*asynq.Client.Enqueue` — only the wrapper runs the call under the observer.
2. The starter **declares** the operation's identity (`operation("enqueue", task.Type())`,
   client.go: span name `enqueue`, the `messaging.system`/`messaging.operation` labels, the
   task type as `messaging.destination.name` detail) and puts it on the ctx. It emits nothing.
3. The enqueue runs under the **observer**, not an executor. `newClient` injects the required
   `*outbound.Runtime` (`center`) — the governance family's sole injection point, the one object
   a client reads its resilience/fault authorities from (`center.ResilienceClient()`, `center.FaultClient()`) —
   but an asynq producer client exposes no seam for a resilience executor (client.go:57-59), so no
   authority from the center governs this path: nothing throttles or retries, and a rate-limit /
   open-circuit / fault rule on `asynq:<addr>` is never consulted.
   The observer **emits**: the span, the call-level `messaging.client.operation.duration`,
   the attempt-level `messaging.client.attempt.duration` histograms, the `messaging.client.active_requests`
   gauge, the `resilience.client.calls` counter and the `_app_asynq_access` access log.
4. `Client.EnqueueContext` writes the task to Redis (asynq semantics: queue/priority from opts).
5. The worker's `ServeMux` matches the task type against the registered pattern (`:` groups
   for middleware scoping) and invokes your `HandlerFunc` on one of `concurrency` slots.
6. Handler returns nil → done, span ends without error. Handler returns error → **asynq's
   retry domain** (default 25 retries with exponential backoff — see
   [asynq retries](https://github.com/hibiken/asynq#retries)); the starter adds nothing.
7. A panic inside the handler is recovered by asynq's own guard and also retried.

---

## 3. Per-key behavior reference

Instance prefix: `spring.asynq.<name>.*`; the prefix names the implementation, so
every entry is an instance and is bound directly by `conf.BindEach`. There is no
`backend` discriminator.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `spring.asynq.<n>.addr` | string | — | Redis `host:port`; also forms the observer's service label `asynq:<addr>`. Required (`expr:"$ != ''"`). | Missing → bind-time startup error. |
| `..username` / `..password` | string | empty | Redis ACL auth. | Wrong → enqueue/handler failures at runtime, not at boot (health probe catches it). |
| `..db` | int | 0 | Redis database index. | Mismatched db between producer/worker instances → tasks enqueued but never consumed. |
| `..tls.*` | block | off | Shared security (`enabled`, `cert-file`, `key-file`, `ca-file`, `server-name`, `insecure-skip-verify`); when on, DefaultDriver builds a TLS RedisClientOpt (driver.go:58-77). | Half-configured TLS → driver build error at bean construction. |
| `..concurrency` | int | 10 | Worker: max tasks processed concurrently. No effect on a producer-only instance. | Too low → queue backlog; silently irrelevant when `server.enabled=false`. |
| `..queues` | map[string]int | empty → asynq "default":1 | queue → priority weight (higher = processed more often). ⚠ your `asynq.Queue(...)` enqueue option must name a configured queue (or the fallback default), or the worker never picks it up. | Enqueue to an unlisted queue → task sits pending forever. |
| `..shutdown-timeout` | duration | 8s | Bounds the worker's drain (`srv.Shutdown()`); ctx passed to `Stop` is unused — the drain rides this timeout (client.go:176-183). | Too low → in-flight tasks abandoned mid-run on deploy. |
| `..server.enabled` | bool | false | **Worker opt-in switch.** Also gates whether the `*Server` bean exists at all — an `autowire:"a:server"` without it fails wiring. | Injecting the worker without this key → container "bean not found". |
| `..health` | bool | true | Contributes the `asynq:<name>` health.Indicator (probes Redis via a fresh inspector); false keeps the instance out of aggregate health. | false → no indicator bean; readiness of that Redis is no longer reported. |
| `..driver` | string | `""` | Names the Driver bean to assemble this instance through. Empty inherits `spring.asynq.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` (always registered) is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. Naming a missing bean fails startup. | Several `Driver` beans and the key left empty → startup ambiguity error (`found 2 beans for tag "" and type ...`); select one per instance by name. |
| `..default-driver` | string | `""` | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error. |

---

## 4. Verification & fault drills

### 4.1 Round trip (job executes)

```bash
docker compose up -d && go run .        # "Asynq round trip OK: hello asynq"
./examples/basic/wiring_test.go/check.sh                      # scripted: compose -p gs-asynq-example, marker assert
```

### 4.2 Health

The per-instance indicator `asynq:a` does an Inspector round trip on `default`:

```bash
docker stop asynq-redis
curl -s :9370/healthz | grep asynq      # flips DOWN; recovers on restart
docker start asynq-redis
```

### 4.3 Retry on failure (asynq domain)

Make the handler return an error once (e.g. fail on first delivery):

```go
if atomic.AddInt32(&tries, 1) == 1 { return fmt.Errorf("boom") }
```

The task re-runs per asynq's retry policy (default 25, exponential backoff) — watch:

```bash
redis-cli -n 1 keys '*'                  # asynq keeps retry state in Redis
grep -c "boom" <log>                     # handler error surfaces via asynq's logs
```

### 4.4 Drain on shutdown

Start a slow handler (sleep 3s), send a task, then `kill -TERM` the process during the run:
the worker drains up to `shutdown-timeout` (8s default) before exiting; a timeout shorter
than the run abandons it (asynq then retries it on the next delivery — asynq semantics).

### 4.5 Governance (not wired on this path)

The enqueue path carries no resilience executor (§2.3 step 3): a governance rule on service
`asynq:<addr>` — a rate limit, an open circuit, an injected fault — is never consulted, so
`Client.Enqueue` always reaches Redis. `newClient` still injects the required
`*outbound.Runtime` (`center`, the governance family's sole injection point), but an asynq
producer client has no seam to apply it.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Container fails: bean `a:server` not found | `server.enabled` not set (worker opt-in) | Set `spring.asynq.<n>.server.enabled=true` or drop the autowire. |
| Tasks enqueued but never run | Worker not enabled; enqueue to a queue not in `queues`; producer and worker on different `db` | Align config; enqueue with `asynq.Queue("<listed>")`. |
| No governance on the enqueue path | The asynq producer client has no seam for a resilience executor, so the injected `*outbound.Runtime` cannot be applied (client.go:57-59) | By design: calls are observed only (span/metrics/access log), never throttled; use the wrapper's `Enqueue` (client.go:71) for the observed path. |
| Health DOWN though enqueue works | `default` queue never created / ACL limits Inspector | Health checks the `default` queue specifically; ensure Redis reachable and permissions. |
| Tasks lost on deploy | `shutdown-timeout` shorter than in-flight run | Raise it above the longest expected task. |
| Boot error `found 2 beans for tag "" and type "...asynq.Driver"` | The application registered its own `Driver` but an entry left `driver` empty; the bundled `DefaultDriver` is always registered too, and the container never picks one on the user's behalf | Give the bean a name (`.Name("corp")`) and select it: `spring.asynq.default-driver = corp` once, or `spring.asynq.<name>.driver = corp` on the instances to build through it (empty = the single Driver bean; naming a missing bean fails startup). |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 12 instance-prefixed (incl. 6 tls sub-keys) |
| Required | 1 (`addr`) |
| Quickstart external deps | 1 (Redis) |
| "Watch out" entries | 5 |

Design suspects (kept from the prior edition, plus new findings; the former
"dead driver selection" entry is fixed):

- Producer and worker share one Config although only addr/auth/tls are truly common;
  `concurrency`/`queues`/`shutdown-timeout` are worker-only keys at top level.
- The promoted `*asynq.Client` methods (`EnqueueContext`, etc.) bypass the observation
  seam — easy to call by accident; and the constructor injects the required
  `*outbound.Runtime` that an asynq producer client has no seam to apply, so the parameter is
  currently unused on this path.
