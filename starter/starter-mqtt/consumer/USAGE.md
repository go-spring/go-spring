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
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

NewConsumer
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

1. The configured OTel propagator extracts the trace context, and the traffic
   propagator the load-test marker, from the MQTT 5 user properties.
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
connection. The re-subscribe runs on a goroutine of the consumer's own, not on
the connection manager's callback: a broker that withholds SUBACK delays only
that goroutine, for at most 10s, and does not delay `Stop`. `Stop` cancels a
re-subscribe still waiting and bounds every UNSUBSCRIBE the same 10s.

## 3. Configuration keys

All keys live under `spring.messaging.consumer.<name>.`.

### 3.1 Connection

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `mqtt`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.mqtt.consumer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.mqtt.consumer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.consumer` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `broker` | string | — | **Required**; e.g. `tcp://host:1883`. Scheme selects the transport: `tcp`, `mqtt`, `ws` (or none) is plaintext; `ssl`, `tls`, `mqtts`, `mqtt+ssl`, `tcps`, `wss` use TLS. Binding checks scheme/TLS consistency: an unknown scheme, a plaintext scheme with `tls.enabled=true`, and a TLS scheme with custom `tls.*` keys but `tls.enabled=false` are all rejected (see §3.2). |
| `client-id` | string | "" | Client id presented to the broker; empty asks the MQTT 5 broker to assign one (`AssignedClientID` in CONNACK). **Must be unique per live connection.** |
| `username` / `password` | string | "" | Broker auth. |
| `clean-session` | bool | true | MQTT 5 Clean Start on the first connection only: true discards existing session state when the first connection is made; later reconnects by the same manager use Clean Start false. |
| `keep-alive` | duration | `30s` | PING interval, sent as a 16-bit count of seconds; it must be `0`–`65535s`, and anything else is rejected at bind time. |
| `connect-timeout` | duration | `10s` | Per-attempt broker connect timeout; `0` falls back to autopaho's 10s default (it does not disable the bound). |
| `ping` | bool | false | Startup connectivity check: wait once for the first broker connection after the manager is created, bounded by `ping-timeout`; failure disconnects the manager and fails boot. |
| `ping-timeout` | duration | `1500ms` | Budget of the one startup connection wait. |
| `health` | bool | true | Contribute a readiness/startup indicator (`mqtt-consumer:<name>`, probe = `(*Consumer).Ping`). |

### 3.2 TLS

TLS itself is selected by the `broker` URL scheme. `tls.enabled` only decides
whether this custom TLS block is built and loaded. Binding (`ConnConfig.Validate`)
rejects contradictory or undialable combinations:

- `ssl`, `tls`, `mqtts`, `mqtt+ssl`, `tcps` or `wss` scheme + `tls.enabled=true`:
  the block below configures the TLS handshake.
- `ssl`, `tls`, `mqtts`, `mqtt+ssl`, `tcps` or `wss` scheme + `tls.enabled=false`:
  TLS still runs with Go's default TLS configuration (system roots, host
  verification); the keys below must all be empty — any custom key fails binding
  because it would be ignored.
- `tcp`, `mqtt`, `ws` or empty scheme: plaintext; `tls.enabled` must be false —
  setting it true fails binding (the scheme is plaintext, so TLS would not turn
  on).
- Any other scheme: rejected at binding (the connect loop refuses it too).

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls.enabled` | bool | false | Build and apply the custom TLS block below. Does not turn TLS on or off by itself. |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client certificate pair; effective only when `tls.enabled=true`. |
| `tls.ca-file` | string | "" | CA used to verify the broker; effective only when `tls.enabled=true`. |
| `tls.server-name` | string | "" | SNI / verification name; effective only when `tls.enabled=true`. |
| `tls.insecure-skip-verify` | bool | false | Skip verification (never in production); effective only when `tls.enabled=true`. |

### 3.3 Consumer identity

| Key | Type | Default | Behavior |
|---|---|---|---|
| `group` | string | "" | Shared-subscription group. Empty = plain subscription; non-empty maps every topic to `$share/<group>/<topic>`. Must not contain `/` (rejected when the configuration is bound). |
| `topics` | list | — | **Required** (at least one); every topic is subscribed at QoS 1. |

## 4. Governance and observability

- The service label is `mqtt:<redacted broker>` — the `broker` string with URL
  credentials redacted (`RedactURL`). It is the label inbound governance rules
  match on. Inbound admission applies rate limiting, bulkhead and fault
  injection; circuit breaking is outbound-only.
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
| Boot fails `mqtt client connect failed` | Unreachable broker, bad auth/TLS | Fix connectivity or credentials; the startup wait runs only with `ping=true`. Check that the broker URL scheme and `tls.enabled` match the intended TLS mode. |
| Boot hangs | `ping=true` with a black-holed address and a large `ping-timeout` | Leave `ping` off or set a small `ping-timeout`. |
| Reconnect storm / client kicked | Duplicate `client-id` | Give every live connection a distinct id (or leave it empty — the broker assigns one). |
| Binding fails `tls.enabled=true adds no TLS` | Plaintext scheme (`tcp`/`mqtt`/`ws`/none) with `tls.enabled=true` | Use a TLS scheme (`ssl`/`tls`/`mqtts`/`mqtt+ssl`/`tcps`/`wss`), or turn `tls` off; the broker URL scheme alone selects TLS. |
| Binding fails `tls.enabled=false ignores the custom tls keys` | TLS scheme with `tls.ca-file`/`cert-file`/`key-file`/`server-name`/`insecure-skip-verify` set but `tls.enabled=false` | Set `tls.enabled=true` to load them, or remove the custom keys to use Go's default TLS configuration. |
| Binding fails `unsupported broker scheme` | The `broker` URL scheme is not supported (or the address lacks `//` and parses as a scheme) | Use `tcp`/`mqtt`/`ws`/`ssl`/`tls`/`mqtts`/`mqtt+ssl`/`tcps`/`wss`; write a scheme-less address as `//host:port`. |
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
