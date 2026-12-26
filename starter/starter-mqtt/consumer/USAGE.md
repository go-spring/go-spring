# starter-mqtt consumer — Usage Reference

Detailed reference for the inbound MQTT starter. Overview:
[README.md](README.md). Outbound side: [../producer](../producer). Connection
keys, TLS and message conventions are shared with the producer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.consumer.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.consumer"))`; only entries whose
`backend` is `mqtt` are claimed. Each entry becomes one `gs.Server`. Each
instance also registers a readiness/startup health indicator (named
`mqtt-consumer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-mqtt/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) fires
        └─ conf.BindByBackend("${spring.messaging.consumer}", "mqtt")
              └─ Provide(newConsumer, IndexArg name/config/driver/middleware)
                   .Name(name).As[gs.Server]()

newConsumer
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateConsumer → common.Dial: broker URL, MQTT 5 options, lifecycle
     log/counter bridge; the consumer's delivery route and reconnect restore
     are installed
  3. startup probe (opt-in): with ping=true wait once for the first connection,
     bounded by ping-timeout and disconnecting on failure (with ping=false the
     connection is established asynchronously and Run's first subscription
     waits for it)
  4. build the inbound handle (observe → admission → handler); wrap the single
     application handler with recover + optional middleware

Run  — after the readiness signal, SUBSCRIBE every topic (QoS 1, with the
       shared-subscription prefix when group is set), then block until ctx is
       cancelled or Stop is called. Run only starts and blocks; the once-guarded cleanup belongs to Stop: cancel the wait, unsubscribe every topic and disconnect; Stop
       is therefore idempotent and returns the disconnect error.
```

Startup connectivity is opt-in via `ping` (default false): when set, the
constructor waits once for the first broker connection, bounded by
`ping-timeout`; otherwise the connection is established asynchronously and the
first subscription (in Run) waits for it instead of failing the server. A
broker problem then surfaces as a consumer that is not yet receiving.

## 2. Delivery semantics

Every delivered publish runs synchronously on the autopaho callback:

1. The trace context and the load-test marker are extracted from the MQTT 5
   user properties.
2. The envelope is rebuilt: user properties become headers; the reserved
   `x-msg-key` property is lifted back into `Message.Key`. `Timestamp` stays
   zero — MQTT has no publish-time property.
3. The delivery runs through the inbound handle: observe → admission (rate
   limit / bulkhead / fault) → handler.
4. MQTT has **no application-level nack** — the transport ack is already sent.
   A governance refusal is logged as a warning and the message is dropped; a
   handler error is logged as an error and is not redelivered. Bounding retries
   (or a dead-letter path) is the handler's job.

The topic passed to the handler is the delivered topic (without the
`$share/<group>/` prefix): the subscription registry is keyed by the delivered
topic, so only the SUBSCRIBE string carries the prefix.

On every reconnect the consumer re-subscribes every live topic, because MQTT
sessions without persistence lose their subscriptions on a new network
connection.

## 3. Configuration keys

All keys live under `spring.messaging.consumer.<name>.`.

### 3.1 Connection

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `mqtt`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.mqtt.consumer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.mqtt.consumer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.consumer` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `broker` | string | — | **Required**; e.g. `tcp://host:1883`, `ssl://` for MQTTS. |
| `client-id` | string | "" | Client id presented to the broker; empty = library generated. **Must be unique per live connection.** |
| `username` / `password` | string | "" | Broker auth. |
| `clean-session` | bool | true | Clean Start on the first connection: discard existing session state. |
| `keep-alive` | duration | `30s` | PING interval. |
| `connect-timeout` | duration | `10s` | Per-attempt broker connect timeout; `0` disables the bound. |
| `ping` | bool | false | Startup connectivity check: wait once for the first broker connection after the manager is created, bounded by `ping-timeout`; failure disconnects the manager and fails boot. |
| `ping-timeout` | duration | `1500ms` | Budget of the one startup connection wait. |
| `health` | bool | true | Contribute a readiness/startup indicator (`mqtt-consumer:<name>`, probe = `(*Consumer).Ping`). |

### 3.2 TLS

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls.enabled` | bool | false | Enable transport encryption. |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client certificate pair. |
| `tls.ca-file` | string | "" | CA used to verify the broker. |
| `tls.server-name` | string | "" | SNI / verification name. |
| `tls.insecure-skip-verify` | bool | false | Skip verification (never in production). |

### 3.3 Consumer identity

| Key | Type | Default | Behavior |
|---|---|---|---|
| `group` | string | "" | Shared-subscription group. Empty = plain subscription; non-empty maps every topic to `$share/<group>/<topic>`. Must not contain `/`. |
| `topics` | list | — | **Required** (at least one); every topic is subscribed at QoS 1. |

## 4. Governance and observability

- The service label is `mqtt:<broker>` — exactly the `broker` string. All
  consumer instances over the same broker share limiter/breaker state.
- Each delivery declares the operation (`messaging.system=mqtt`,
  `messaging.operation=process`, topic as detail) and runs under the inbound
  handle, which emits the span, duration metrics, active-request gauge and the
  access log.
- The access log tag is `mqtt.access`.
- A custom Driver sets `Observe` on `DefaultDriver` to replace the
  direction-scoped OTel observer; otherwise the starter creates one for the
  `go-spring.org/starter-mqtt/consumer` scope.

## 5. Health probe

`(*Consumer).Ping` calls autopaho's `AwaitConnection` under the caller's
context, bounded to one second when the caller supplies no deadline. When the
connection is up it returns immediately; when it is down it blocks until
autopaho re-establishes the connection or the budget runs out. The indicator has
no `Groups`, so the collector's default routes it to readiness + startup, never
liveness.

## 6. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `mqtt client connect failed` | Unreachable broker, bad auth/TLS | Fix connectivity or credentials; the startup wait runs only with `ping=true`. |
| Boot hangs | `ping=true` with a black-holed address and a large `ping-timeout` | Leave `ping` off or set a small `ping-timeout`. |
| Reconnect storm / client kicked | Duplicate `client-id` | Give every live connection a distinct id (or leave it empty). |
| Messages dropped with a governance warning | Admission refused the delivery | MQTT cannot nack; tune limits or accept the drop. |
| Handler failures never redelivered | MQTT has no application-level nack | Build retry/dead-letter inside the handler. |
| Subscriptions lost after reconnect | — | The consumer restores them on every reconnect; check the reconnect logs. |
| No traces/metrics | `starter-otel` not imported | The inbound handle and connection-state counter ride the OTel globals. |

## 7. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `mqtt-consumer:<name>`, probe over `(*Consumer).Ping`.
- The raw connection manager is package-private: the Consumer is the only
  entry.
- A custom `Driver` replaces only consumer connection assembly; governance
  stays one step up, in the Consumer bean.
