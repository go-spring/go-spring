# starter-asynq/client Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the client package source (`starter.go`, `client.go`, `driver.go`, `config.go`,
`health.go`). **Asynq's own semantics — task types, retries, scheduling, queues — are
[asynq's documentation](https://github.com/hibiken/asynq)**; everything below is go-spring's
increment (assembly, observability, health).

**Activation**: any `spring.asynq.client.<name>` subtree (`gs.OnProperty("spring.asynq.client")`).
The prefix names the implementation, so every entry is an instance and is bound directly
(`conf.BindEach`); there is no `backend` discriminator. One instance yields one producer
`*Client`. The worker `*Server` is a separate entry under `spring.asynq.server.<name>`,
registered by importing `go-spring.org/starter-asynq/server`.

---

## 1. Assembly & timing

### 1.1 Bean lifecycle timeline

```
import go-spring.org/starter-asynq/client
  └─ init: gs.Module(gs.OnProperty("spring.asynq.client"))         [starter.go]
        └─ conf.BindEach("${spring.asynq.client}", per <name>):
             ├─ expr validation on Config (addr != '' — fail at BIND time)
             ├─ Provide(newClient).Name(<name>).Destroy            [always]
             └─ unless health=false → Provide(health.Indicator).Name("asynq-client:"+<name>).
                As[health.Indicator]()
gs.Run()
  ├─ bean wiring: app beans autowire *Client by instance name
  └─ ctor newClient: resolves RedisConnOpt, then NewClient fixes the service label
       (label.ServiceLabel("asynq", addr)) and builds the governance executor from
       the injected *outbound.Runtime — no Init hook
```

### 1.2 Design rationale cited from source

- **The driver only constructs**: the bundled `DefaultDriver` only builds the
  `asynq.RedisConnOpt` from `Config`; a company `Driver` replaces only this side's
  connection assembly.
- **Health probes via a fresh Redis client per check**, sending Redis's own `PING`
  (health.go), so it verifies reachability without coupling to the producer/worker
  lifecycle or requiring any asynq queue to have been registered.

### 1.3 One enqueue, layer by layer

1. App calls the **wrapper's** `Client.Enqueue(ctx, task, opts...)`. Do not call the
   promoted `*asynq.Client.Enqueue` — only the wrapper runs the call under the executor.
2. The starter **declares** the operation's identity (`operation("enqueue", task.Type())`:
   span name `enqueue`, the `messaging.system`/`messaging.operation` labels, the task
   type as `messaging.destination.name` detail) and names the service label `asynq:<addr>`.
3. The enqueue runs under the **executor** built in `NewClient` from the injected
   `*outbound.Runtime`: rate limit, breaker, timeout/retry and fault rules on
   `asynq:<addr>` apply to every call. The observe wrapper emits the span, the call-level
   `messaging.client.operation.duration`, the attempt-level `messaging.client.attempt.duration`
   histograms, the `messaging.client.active_requests` gauge, the `resilience.client.calls`
   counter and the `_app_asynq_access` access log.
4. `Client.EnqueueContext` writes the task to Redis (asynq semantics: queue/priority from opts).

---

## 2. Per-key behavior reference

Instance prefix: `spring.asynq.client.<name>.*`; the prefix names the implementation, so
every entry is an instance and is bound directly by `conf.BindEach`. There is no `backend`
discriminator.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `spring.asynq.client.<n>.addr` | string | — | Redis `host:port`; also forms the governance service label `asynq:<addr>`. Required (`expr:"$ != ''"`). | Missing → bind-time startup error. |
| `..username` / `..password` | string | empty | Redis ACL auth. | Wrong → enqueue failures at runtime, not at boot (health probe catches it). |
| `..db` | int | 0 | Redis database index. | Mismatched db between client and server entries → tasks enqueued but never consumed. |
| `..tls.*` | block | off | Shared security (`enabled`, `cert-file`, `key-file`, `ca-file`, `server-name`, `insecure-skip-verify`); when on, DefaultDriver builds a TLS RedisClientOpt. | Half-configured TLS → driver build error at bean construction. |
| `..health` | bool | true | Contributes the `asynq-client:<name>` health.Indicator (sends Redis `PING` via a fresh client); false keeps the instance out of aggregate health. | false → no indicator bean; readiness of that Redis is no longer reported. |
| `..driver` | string | `""` | Names the Driver bean to assemble this instance through. Empty inherits `spring.asynq.client.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` (always registered) is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. Naming a missing bean fails startup. | Several `Driver` beans and the key left empty → startup ambiguity error (`found 2 beans for tag "" and type ...`); select one per instance by name. |
| `..default-driver` | string | `""` | Family-level key beside the entries (an instance cannot be named `default-driver`): the Driver bean every entry with an empty `driver` is built through. An entry's own `driver` overrides. | Typo → the first entry that inherits it fails at boot. A map under this key → boot error. |
| `..timeout` / `..connect-timeout` / `..retry.*` | timeout/retry block | conservative floor | Static timeout/retry baseline seeded into the governance executor (`resilience.TimeoutRetry`); a pushed governance rule always wins. | Very small timeout → enqueues fail with a timeout sentinel. |

---

## 3. Verification & fault drills

### 3.1 Health

The per-instance indicator `asynq-client:<name>` sends a Redis `PING`:

```bash
docker stop asynq-redis
curl -s :9370/healthz | grep asynq-client     # flips DOWN; recovers on restart
docker start asynq-redis
```

### 3.2 Governance

The enqueue path runs under the executor built in `NewClient` for service `asynq:<addr>`
(§1.3 step 3), so pushed rules — timeout/retry, breaker, rate limit, injected fault —
apply to `Client.Enqueue` without a restart. `examples/governance` wires FileSources and
proves timeout/breaker/rate-limit hot reload against Redis.

---

## 4. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Promoted `EnqueueContext` bypasses governance | Callers invoked the embedded `*asynq.Client` directly | Call the wrapper's `Enqueue` (client.go) so the executor runs. |
| Health DOWN though enqueue works | Redis unreachable or ACL rejects `PING` | Ensure Redis is reachable and `PING` is permitted. |
| Boot error `found 2 beans for tag "" and type "...asynq.Driver"` | The application registered its own `Driver` but an entry left `driver` empty; the bundled `DefaultDriver` is always registered too, and the container never picks one on the user's behalf | Give the bean a name (`.Name("corp")`) and select it: `spring.asynq.client.default-driver = corp` once, or `spring.asynq.client.<name>.driver = corp` on the instances to build through it. |
