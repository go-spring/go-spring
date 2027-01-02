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
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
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
  the chain head's Release(): the executor goes, then the connection is
  disconnected with a 1s grace. Close is idempotent: repeated calls return the
  first result without touching the connection again.
```

Startup connectivity is opt-in via `ping` (default false): when set, the
constructor waits once for the first broker connection, bounded by
`ping-timeout`; otherwise the connection is established asynchronously and a
broker problem surfaces on first publish/consume.

## 2. Published path

`Publish(ctx, topic, msg)`:

1. The envelope headers and ordering key become MQTT 5 user properties (`Key`
   rides the reserved `x-msg-key` property).
2. The configured OTel propagator injects the attempt's trace context into the
   user properties; the traffic propagator stamps the load-test marker (both
   no-ops without their instrumentation).
3. The message runs through the publish chain, then the governed chain:
   observe → rate limit/breaker → fault → `ConnectionManager.Publish` at QoS 1.

Retry stays zero (exactly once) by default ON PURPOSE: a publish is not
idempotent, so a retry is a second message. A governance `retry.*` rule does not re-send either;
set `retry-writes=true` on the instance to opt in (for publishes made idempotent by the caller), and
own that guarantee. The static baseline lives under
`governance.*` beside the top-level MQTT dial options (`connect-timeout` among them); it holds `timeout` and `retry.*` only.

## 3. Configuration keys

All keys live under `spring.messaging.publisher.<name>.`.

### 3.1 Connection

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `mqtt`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.mqtt.producer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.mqtt.producer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.publisher` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `broker` | string | — | **Required**; e.g. `tcp://host:1883`. Scheme selects the transport: `tcp`, `mqtt`, `ws` (or none) is plaintext; `ssl`, `tls`, `mqtts`, `mqtt+ssl`, `tcps`, `wss` use TLS. Binding checks scheme/TLS consistency: an unknown scheme, a plaintext scheme with `tls.enabled=true`, and a TLS scheme with custom `tls.*` keys but `tls.enabled=false` are all rejected (see §3.2). |
| `client-id` | string | "" | Client id presented to the broker; empty asks the MQTT 5 broker to assign one (`AssignedClientID` in CONNACK). **Must be unique per live connection.** |
| `username` / `password` | string | "" | Broker auth. |
| `clean-session` | bool | true | MQTT 5 Clean Start on the first connection only: true discards existing session state when the first connection is made; later reconnects by the same manager use Clean Start false. |
| `keep-alive` | duration | `30s` | PING interval, sent as a 16-bit count of seconds; it must be `0`–`65535s`, and anything else is rejected at bind time. |
| `connect-timeout` | duration | `10s` | Per-attempt broker connect timeout; `0` falls back to autopaho's 10s default (it does not disable the bound). |
| `ping` | bool | false | Startup connectivity check: wait once for the first broker connection after the manager is created, bounded by `ping-timeout`; failure disconnects the manager and fails boot. |
| `ping-timeout` | duration | `1500ms` | Budget of the one startup connection wait. |
| `health` | bool | true | Contribute a readiness/startup indicator (`mqtt-producer:<name>`, probe = `(*Publisher).Ping`). |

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

### 3.3 Governance baseline

| Key | Type | Default | Behavior |
|---|---|---|---|
| `governance.timeout` | duration | unset | Static call timeout when no pushed rule names one. |
| `governance.retry.*` | block | none | Static retry schedule; absent = exactly once. Takes effect on publishes only with `retry-writes=true`. |
| `retry-writes` | bool | false | Lifts the no-retry guard on publishes: only when true does a governance retry re-send; A retry rule without it never re-sends; with it, duplicates are the configurer's responsibility. |

## 4. Governance and observability

- The service label is `mqtt:<redacted broker>` — the `broker` string with URL
  credentials redacted (`RedactURL`). It is the label outbound governance rules
  match on; each publisher instance owns its own governance chain and
  circuit-breaker state.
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
| Boot fails `mqtt client connect failed` | Unreachable broker, bad auth/TLS | Fix connectivity or credentials; the startup wait runs only with `ping=true`. Check that the broker URL scheme and `tls.enabled` match the intended TLS mode. |
| Boot hangs | `ping=true` with a black-holed address and a large `ping-timeout` | Leave `ping` off or set a small `ping-timeout`. |
| Reconnect storm / client kicked | Duplicate `client-id` | Give every live connection a distinct id (or leave it empty — the broker assigns one). |
| Binding fails `tls.enabled=true adds no TLS` | Plaintext scheme (`tcp`/`mqtt`/`ws`/none) with `tls.enabled=true` | Use a TLS scheme (`ssl`/`tls`/`mqtts`/`mqtt+ssl`/`tcps`/`wss`), or turn `tls` off; the broker URL scheme alone selects TLS. |
| Binding fails `tls.enabled=false ignores the custom tls keys` | TLS scheme with `tls.ca-file`/`cert-file`/`key-file`/`server-name`/`insecure-skip-verify` set but `tls.enabled=false` | Set `tls.enabled=true` to load them, or remove the custom keys to use Go's default TLS configuration. |
| Binding fails `unsupported broker scheme` | The `broker` URL scheme is not supported (or the address lacks `//` and parses as a scheme) | Use `tcp`/`mqtt`/`ws`/`ssl`/`tls`/`mqtts`/`mqtt+ssl`/`tcps`/`wss`; write a scheme-less address as `//host:port`. |
| Publish retried/duplicated | `governance.retry.*` declared with `retry-writes=true` | A publish is not idempotent; leave `retry-writes=false` or remove the retry schedule. |
| No traces/metrics | `starter-otel` not imported | The executor and connection-state counter ride the OTel globals. |

## 7. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `mqtt-producer:<name>`, probe over `(*Publisher).Ping`.
- The raw connection manager is package-private: the Publisher is the only
  entry.
- A custom `Driver` replaces only producer connection assembly; governance
  stays one step up, in the Publisher bean.
