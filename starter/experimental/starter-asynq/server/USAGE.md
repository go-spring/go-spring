# starter-asynq/server Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the server package source (`starter.go`, `server.go`, `driver.go`, `config.go`). **Asynq's own semantics — task types, retries, scheduling, queues — are
[asynq's documentation](https://github.com/hibiken/asynq)**; everything below is go-spring's
increment (assembly, lifecycle, health).

**Activation**: any `spring.asynq.server.<name>` subtree (`gs.OnProperty("spring.asynq.server")`).
The prefix names the implementation, so every entry is an instance and is bound directly
(`conf.BindEach`); there is no `backend` discriminator. One instance yields one worker
`*Server` exported as `gs.Server`. The producer `*Client` is a separate entry under
`spring.asynq.client.<name>`, registered by importing `go-spring.org/starter-asynq/client`.

---

## 1. Assembly & timing

### 1.1 Bean lifecycle timeline

```
import go-spring.org/starter-asynq/server
  └─ init: gs.Module(gs.OnProperty("spring.asynq.server"))         [starter.go]
        └─ conf.BindEach("${spring.asynq.server}", per <name>):
             ├─ expr validation on Config (addr != '' — fail at BIND time)
             ├─ Provide(NewServer).Name("asynq.server."+<name>).
             │    .Destroy((*Server).Close).As[gs.Server]()
             └─ unless health=false → Provide(health.Indicator).Name("asynq-server:"+<name>).
                As[health.Indicator]()
gs.Run()
  ├─ bean wiring: app beans autowire *Server by "asynq.server.<name>"
  ├─ ctor NewServer: resolves RedisConnOpt, builds asynq.NewServer(connOpt,
  │    Config{Concurrency, Queues, ShutdownTimeout}) — no Init hook
  ├─ Rooter Init phase: app Service.Init registers handlers (mux created lazily;
  │  registration may also happen later, but handlers are fixed once the worker
  │  starts consuming)
  ├─ Server.Run: srv.Start(mux), <-sig.TriggerAndWait() → waits for the readiness
  │    barrier, then blocks on <-ctx.Done()
  └─ on SIGTERM: Server.Stop → srv.Shutdown() drains in-flight tasks bounded by
       shutdown-timeout
```

### 1.2 Design rationale cited from source

- **`Run` uses `Start` + wait-on-ctx, never `asynq.Server.Run`**: asynq's helper
  installs its own signal handler which "would race gs's graceful-shutdown signal
  handling" (server.go). Signal handling stays in gs.
- **Handler errors/panics are asynq's domain**: the server deliberately installs no
  ErrorHandler/recover wrapper — errors and panics inside a handler are asynq's to
  recover and retry, so the starter keeps its own reporting out of the hot path.
- **Health probes via a fresh Redis client per check**, sending Redis's own `PING`
  (starter.go), so it verifies reachability without coupling to the producer/worker
  lifecycle or requiring any asynq queue to have been registered.

### 1.3 One task, layer by layer (dequeue → run)

1. The worker's `ServeMux` matches the task type against the registered pattern
   (`:` groups for middleware scoping) and invokes your `HandlerFunc` on one of
   `concurrency` slots.
2. Handler returns nil → done. Handler returns error → **asynq's retry domain**
   (default 25 retries with exponential backoff — see
   [asynq retries](https://github.com/hibiken/asynq#retries)); the starter adds nothing.
3. A panic inside the handler is recovered by asynq's own guard and also retried.

---

## 2. Per-key behavior reference

Instance prefix: `spring.asynq.server.<name>.*`; the prefix names the implementation, so
every entry is an instance and is bound directly by `conf.BindEach`. There is no `backend`
discriminator.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `spring.asynq.server.<n>.addr` | string | — | Redis `host:port`. Required (`expr:"$ != ''"`). | Missing → bind-time startup error. |
| `..username` / `..password` | string | empty | Redis ACL auth. | Wrong → worker failures at runtime, not at boot (health probe catches it). |
| `..db` | int | 0 | Redis database index. | Mismatched db between client and server entries → tasks enqueued but never consumed. |
| `..tls.*` | block | off | Shared security (`enabled`, `cert-file`, `key-file`, `ca-file`, `server-name`, `insecure-skip-verify`); when on, DefaultDriver builds a TLS RedisClientOpt. | Half-configured TLS → driver build error at bean construction. |
| `..concurrency` | int | 10 | Max tasks processed concurrently. | Too low → queue backlog. |
| `..queues` | map[string]int | empty → asynq "default":1 | queue → priority weight (higher = processed more often). ⚠ your `asynq.Queue(...)` enqueue option must name a configured queue (or the fallback default), or the worker never picks it up. | Enqueue to an unlisted queue → task sits pending forever. |
| `..shutdown-timeout` | duration | 8s | Bounds the worker's drain (`srv.Shutdown()`); ctx passed to `Stop` is unused — the drain rides this timeout (server.go). | Too low → in-flight tasks abandoned mid-run on deploy. |
| `..health` | bool | true | Contributes the `asynq-server:<name>` health.Indicator (sends Redis `PING` via a fresh client); false keeps the instance out of aggregate health. | false → no indicator bean; readiness of that Redis is no longer reported. |
| `..driver` | string | `""` | Names the Driver bean to assemble this instance through. Empty inherits `spring.asynq.server.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` (always registered) is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. Naming a missing bean fails startup. | Several `Driver` beans and the key left empty → startup ambiguity error (`found 2 beans for tag "" and type ...`); select one per instance by name. |
| `..default-driver` | string | `""` | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. An entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error. |

---

## 3. Verification & fault drills

### 3.1 Health

The per-instance indicator `asynq-server:<name>` sends a Redis `PING`:

```bash
docker stop asynq-redis
curl -s :9370/healthz | grep asynq-server     # flips DOWN; recovers on restart
docker start asynq-redis
```

### 3.2 Retry on failure (asynq domain)

Make the handler return an error once (e.g. fail on first delivery):

```go
if atomic.AddInt32(&tries, 1) == 1 { return fmt.Errorf("boom") }
```

The task re-runs per asynq's retry policy (default 25, exponential backoff) — watch:

```bash
redis-cli -n 1 keys '*'                  # asynq keeps retry state in Redis
grep -c "boom" <log>                     # handler error surfaces via asynq's logs
```

### 3.3 Drain on shutdown

Start a slow handler (sleep 3s), send a task, then `kill -TERM` the process during the run:
the worker drains up to `shutdown-timeout` (8s default) before exiting; a timeout shorter
than the run abandons it (asynq then retries it on the next delivery — asynq semantics).

---

## 4. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Container fails: bean `asynq.server.a` not found | No `spring.asynq.server.a` entry | Add the entry (e.g. `spring.asynq.server.a.addr=...`) or drop the autowire. |
| Tasks enqueued but never run | Worker entry missing; enqueue to a queue not in `queues`; client and server entries on different `db` | Align config; enqueue with `asynq.Queue("<listed>")`. |
| Health DOWN though tasks run | Redis unreachable or ACL rejects `PING` | Ensure Redis is reachable and `PING` is permitted. |
| Tasks lost on deploy | `shutdown-timeout` shorter than in-flight run | Raise it above the longest expected task. |
| Boot error `found 2 beans for tag "" and type "...asynq.Driver"` | The application registered its own `Driver` but an entry left `driver` empty; the bundled `DefaultDriver` is always registered too, and the container never picks one on the user's behalf | Give the bean a name (`.Name("corp")`) and select it: `spring.asynq.server.default-driver = corp` once, or `spring.asynq.server.<name>.driver = corp` on the instances to build through it. |
