# starter-nats consumer — Usage Reference

Detailed reference for the inbound NATS starter. Overview:
[README.md](README.md). Outbound side: [../producer](../producer).
Connection keys, TLS and message mapping are shared with the producer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.consumer.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.consumer"))`; only entries whose
`backend` is `nats` are claimed. Each entry becomes one `gs.Server`. Each
instance also registers a readiness/startup health indicator (named
`nats-consumer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-nats/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) fires
        └─ conf.BindByBackend("${spring.messaging.consumer}", "nats")
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

NewConsumer
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateConsumerConn: reconnect/timeout handlers, auth, TLS, nats.Connect
     with RetryOnFailedConnect enabled — construction makes one synchronous
     dial bounded by connect-timeout; a failed dial does not fail boot, the
     connection enters the reconnecting state (retrying on
     max-reconnects/reconnect-wait)
  3. common.CheckStartupConnectivity when ping=true: one flush round trip,
     bounded by ping-timeout; failure drains the connection and fails boot
     (while disconnected the flush cannot complete and fails at ping-timeout)
  4. build the inbound handle (observe → admission → handler); wrap the single
     application handler with recover + optional middleware

Run  — after the readiness signal, QueueSubscribe every topic with the group,
       then block until ctx is cancelled or Stop is called. Run only starts and blocks; the once-guarded cleanup belongs to Stop: cancel the wait, unsubscribe every topic and
       drain the connection; Stop is therefore idempotent and returns the drain
       error.
```

## 2. Delivery semantics

Every message is delivered synchronously on the nats.go callback:

1. The configured OTel propagator extracts the trace context from the message
   headers; the traffic propagator restores the load-test marker.
2. The delivery runs through the inbound handle: observe → admission (rate
   limit / bulkhead / fault) → handler.
3. Core NATS has **no application-level nack**. A governance refusal is logged
   as a warning and the message is dropped; a handler error is logged as an
   error and the message is not redelivered. Bounding retries (or a dead-letter
   path) is the handler's job.

The message mapping preserves Key, Payload and Headers; the ordering key rides
the reserved `x-msg-key` header and is lifted back into `Message.Key`. The
subject the message came from is passed to the handler as the topic.

All configured topics are subscribed under the required `group` (queue group,
competing consumers); a plain broadcast subscription is not modelled. While the
connection is reconnecting, `QueueSubscribe` still registers the subscription
without error and nats.go re-sends it once connected; no message arrives before
the connection is up.

Core NATS has no application-level nack, so this starter cannot redeliver on a
handler failure; the framework's generic redelivery-on-handler-error statement
does not hold here, and retry/dead-letter belongs inside the handler.

## 3. Configuration keys

All keys live under `spring.messaging.consumer.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `nats`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.nats.consumer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.nats.consumer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.consumer` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `url` | string | — | **Required**; server URL, comma-separated for multiple servers. |
| `name` | string | "" | Connection name reported to the server. |
| `username` / `password` / `token` | string | "" | Username/password or token auth. All non-empty auth fields append their NATS option in order (username/password, token, creds-file, nkey-file); there is no mutual-exclusion validation — configure one method. |
| `creds-file` / `nkey-file` | string | "" | NATS 2.x credentials / nkey seed. Same independent-option rule as the other auth fields. |
| `max-reconnects` | int | 60 | `-1` means unlimited; also bounds the background retries after a failed initial dial, closing the connection when exhausted. |
| `reconnect-wait` | duration | `2s` | Delay between reconnect attempts; also used for retries after a failed initial dial. |
| `connect-timeout` | duration | `5s` | Initial dial budget; construction always attempts one synchronous dial, and a failure leaves the connection reconnecting instead of failing boot. |
| `ping` | bool | false | Adds an explicit startup probe: one flush round trip after the driver returns, bounded by `ping-timeout`; failure drains the connection and fails boot. A failed dial no longer fails boot (the connection retries in the background); while disconnected the flush cannot complete, so `ping=true` fails boot at `ping-timeout` and `ping=false` boots normally with the outage showing in the health probe and on first use. |
| `ping-timeout` | duration | `1500ms` | Budget of the one startup round trip. |
| `health` | bool | true | Contribute a readiness/startup indicator (`nats-consumer:<name>`, probe = `(*Consumer).Ping`). |

### 3.2 TLS

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls.enabled` | bool | false | Enable transport encryption. |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client certificate pair. |
| `tls.ca-file` | string | "" | CA used to verify the server. |
| `tls.server-name` | string | "" | SNI / verification name. |
| `tls.insecure-skip-verify` | bool | false | Skip verification (never in production). |

### 3.3 Consumer identity

| Key | Type | Default | Behavior |
|---|---|---|---|
| `group` | string | — | **Required**; queue group applied to every subject (competing consumers). |
| `topics` | list | — | **Required** (at least one); every subject is subscribed under the group, and the handler receives the originating subject. |

## 4. Governance and observability

- The service label is `nats:<redacted url>` — the `url` string with URL
  credentials redacted (`RedactURL`, one entry per comma-separated server). It
  is the label inbound governance rules match on. Inbound admission applies
  rate limiting, bulkhead and fault injection; circuit breaking is
  outbound-only.
- Each delivery declares the operation (`messaging.system=nats`,
  `messaging.operation=process`, subject as detail) and runs under the inbound
  handle, which emits the span, duration metrics, active-request gauge and the
  access log.
- The access log tag is `nats.access`.
- A custom Driver sets `Observe` on `DefaultDriver` to replace the
  direction-scoped OTel observer; otherwise the starter creates one for the
  `go-spring.org/starter-nats/consumer` scope.

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `failed to connect nats` | Local option error: malformed URL, unreadable TLS/credentials file, etc. | An unreachable server or a failed auth/TLS handshake no longer fails boot (the connection retries); fix the configuration, or use `ping=true` to stop an unconnected boot. |
| Boot fails `startup connectivity check failed` | The connection is not established, or the server stops answering the flush round trip | Fix connectivity or credentials; this extra check runs only with `ping=true`, and fails at `ping-timeout` while disconnected. |
| Boot succeeds but health fails / no messages arrive | The initial dial failed and the connection retries in the background (log: `nats connection created in reconnecting state`), or closed after exhausting `max-reconnects` | Check server reachability and credentials; set `ping=true` to catch it at boot. |
| Messages dropped with a governance warning | Admission refused the delivery | Core NATS cannot nack; tune limits or accept the drop. |
| Handler failures never redelivered | Core NATS has no nack | Build retry/dead-letter inside the handler. |
| No traces/metrics | `starter-otel` not imported | The inbound handle and connection-state counter ride the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `nats-consumer:<name>`, probe over `(*Consumer).Ping` (a flush round trip),
  readiness + startup groups via the collector default (never liveness).
- The raw connection is package-private: the Consumer is the only entry.
- A custom `Driver` replaces only consumer connection assembly; governance
  stays one step up, in the Consumer bean.
