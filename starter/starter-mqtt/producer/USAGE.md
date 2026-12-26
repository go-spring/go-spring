# starter-mqtt producer — Usage Reference

Detailed reference for the outbound MQTT starter. Overview:
[README.md](README.md). Inbound side: [../consumer](../consumer). Connection
keys, TLS and message conventions are shared with the consumer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.publisher.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.publisher"))`; only entries whose
`backend` is `mqtt` are claimed. Each entry becomes one `messaging.Publisher`
bean. Each instance also registers a readiness/startup health indicator (named
`mqtt-producer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-mqtt/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) fires
        └─ conf.BindByBackend("${spring.messaging.publisher}", "mqtt")
              └─ Provide(newPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

newPublisher
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreatePublisher → common.Dial: broker URL, MQTT 5 options (client id,
     credentials, clean start, keep-alive, connect timeout, TLS), lifecycle
     log/counter bridge
  3. fail-fast (opt-in): with ping=true wait once for the first connection,
     bounded by ping-timeout; an unreachable broker, bad credentials or TLS
     mismatch aborts boot and the half-open manager is disconnected
  4. build the governed chain over the manager, then the publish chain
     (EnsureID + load-test marking) over it

Close (gs destroy)
  the chain head's Release(true): the executor goes, then the connection is
  disconnected with a 1s grace.
```

Startup connectivity is opt-in via `ping` (default false): when set, the
constructor waits once for the first broker connection, bounded by
`ping-timeout`; otherwise the connection is established asynchronously and a
broker problem surfaces on first publish/consume.

## 2. Published path

`Publish(ctx, topic, msg)`:

1. The envelope headers and ordering key become MQTT 5 user properties (`Key`
   rides the reserved `x-msg-key` property).
2. The OTel propagator injects W3C trace context into the user properties; the
   traffic propagator stamps the load-test marker (both no-ops without their
   instrumentation).
3. The message runs through the publish chain, then the governed chain:
   observe → rate limit/breaker → fault → `ConnectionManager.Publish` at QoS 1.

Retry stays zero (exactly once) by default ON PURPOSE: a publish is not
idempotent, so a retry is a second message. The static baseline lives under
`governance.*` because `connect-timeout` is already a top-level MQTT dial key.

## 3. Configuration keys

All keys live under `spring.messaging.publisher.<name>.`.

### 3.1 Connection

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `mqtt`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.mqtt.producer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.mqtt.producer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.publisher` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `broker` | string | — | **Required**; e.g. `tcp://host:1883`, `ssl://` for MQTTS. |
| `client-id` | string | "" | Client id presented to the broker; empty = library generated. **Must be unique per live connection.** |
| `username` / `password` | string | "" | Broker auth. |
| `clean-session` | bool | true | Clean Start on the first connection: discard existing session state. |
| `keep-alive` | duration | `30s` | PING interval. |
| `connect-timeout` | duration | `10s` | Per-attempt broker connect timeout; `0` disables the bound. |
| `ping` | bool | false | Startup connectivity check: wait once for the first broker connection after the manager is created, bounded by `ping-timeout`; failure disconnects the manager and fails boot. |
| `ping-timeout` | duration | `1500ms` | Budget of the one startup connection wait. |
| `health` | bool | true | Contribute a readiness/startup indicator (`mqtt-producer:<name>`, probe = `(*Publisher).Ping`). |

### 3.2 TLS

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls.enabled` | bool | false | Enable transport encryption. |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client certificate pair. |
| `tls.ca-file` | string | "" | CA used to verify the broker. |
| `tls.server-name` | string | "" | SNI / verification name. |
| `tls.insecure-skip-verify` | bool | false | Skip verification (never in production). |

### 3.3 Governance baseline

| Key | Type | Default | Behavior |
|---|---|---|---|
| `governance.timeout` | duration | unset | Static call timeout when no pushed rule names one. |
| `governance.connect-timeout` | duration | unset | Static per-attempt connection budget. |
| `governance.retry.*` | block | none | Static retry schedule; absent = exactly once. |

## 4. Governance and observability

- The service label is `mqtt:<broker>` — exactly the `broker` string. All
  publisher instances over the same broker share limiter/breaker state.
- Each publish declares the operation (`messaging.system=mqtt`,
  `messaging.operation=send`, topic as detail) and runs under the executor,
  which emits the span, duration metrics, calls counter and the access log.
- The access log tag is `mqtt.access`.
- A custom Driver sets `Observe` on `DefaultDriver` to replace the
  direction-scoped OTel observer; otherwise the starter creates one for the
  `go-spring.org/starter-mqtt/producer` scope.

## 5. Health probe

`(*Publisher).Ping` calls autopaho's `AwaitConnection` under the caller's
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
| Publish retried/duplicated | `governance.retry.*` declared | A publish is not idempotent; remove the retry schedule. |
| No traces/metrics | `starter-otel` not imported | The executor and connection-state counter ride the OTel globals. |

## 7. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `mqtt-producer:<name>`, probe over `(*Publisher).Ping`.
- The raw connection manager is package-private: the Publisher is the only
  entry.
- A custom `Driver` replaces only producer connection assembly; governance
  stays one step up, in the Publisher bean.
