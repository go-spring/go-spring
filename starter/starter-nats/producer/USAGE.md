# starter-nats producer — Usage Reference

Detailed reference for the outbound NATS starter. Overview:
[README.md](README.md). Inbound side: [../consumer](../consumer).
Connection keys, TLS and message mapping are shared with the consumer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.publisher.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.publisher"))`; only entries whose
`backend` is `nats` are claimed. Each entry becomes one `messaging.Publisher`
bean. Each instance also registers a readiness/startup health indicator (named
`nats-producer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-nats/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) fires
        └─ conf.BindByBackend("${spring.messaging.publisher}", "nats")
              └─ Provide(newPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

newPublisher
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateProducerConn: reconnect/timeout handlers, auth, TLS, nats.Connect
  3. common.CheckStartupConnectivity when ping=true; a failed check drains the
     connection and fails boot
  4. build the governed chain over the connection, then the publish chain
     (EnsureID + load-test marking) over it

Close (gs destroy)
  the chain head's Release(true): the executor goes, then the connection drains,
  letting in-flight subscriptions finish before the socket closes.
```

## 2. Published path

`Publish(ctx, topic, msg)`:

1. The envelope becomes a `nats.Msg`: subject chosen per call, payload, headers,
   and the ordering key in the reserved `x-msg-key` header.
2. The OTel propagator injects W3C trace context into the message headers; the
   traffic propagator stamps the load-test marker (both no-ops without their
   instrumentation).
3. The message runs through the publish chain, then the governed chain:
   observe → rate limit/breaker → fault → `PublishMsg`.

Retry stays zero (exactly once) by default ON PURPOSE: a publish is not
idempotent, so a retry is a second message. The static baseline lives under
`governance.*` because `connect-timeout` is already a top-level NATS dial key.

## 3. Configuration keys

All keys live under `spring.messaging.publisher.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `nats`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.nats.producer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.nats.producer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.publisher` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `url` | string | — | **Required**; server URL, comma-separated for multiple servers. |
| `name` | string | "" | Connection name reported to the server. |
| `username` / `password` / `token` | string | "" | Auth alternatives. |
| `creds-file` / `nkey-file` | string | "" | NATS 2.x credentials / nkey seed. |
| `max-reconnects` | int | 60 | `-1` means unlimited. |
| `reconnect-wait` | duration | `2s` | Delay between reconnect attempts. |
| `connect-timeout` | duration | `5s` | Initial dial budget. |
| `ping` | bool | false | Startup connectivity check: one flush round trip after the driver returns, bounded by `ping-timeout`; failure drains the connection and fails boot. |
| `ping-timeout` | duration | `1500ms` | Budget of the one startup round trip. |
| `health` | bool | true | Contribute a readiness/startup indicator (`nats-producer:<name>`, probe = `(*Publisher).Ping`). |

### 3.2 TLS

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls.enabled` | bool | false | Enable transport encryption. |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client certificate pair. |
| `tls.ca-file` | string | "" | CA used to verify the server. |
| `tls.server-name` | string | "" | SNI / verification name. |
| `tls.insecure-skip-verify` | bool | false | Skip verification (never in production). |

### 3.3 Governance baseline

| Key | Type | Default | Behavior |
|---|---|---|---|
| `governance.timeout` | duration | unset | Static call timeout when no pushed rule names one. |
| `governance.connect-timeout` | duration | unset | Static per-attempt connection budget. |
| `governance.retry.*` | block | none | Static retry schedule; absent = exactly once. |

## 4. Governance and observability

- The service label is `nats:<url>` — exactly the `url` string. All publisher
  instances over the same server list share limiter/breaker state.
- Each publish declares the operation (`messaging.system=nats`,
  `messaging.operation=send`, subject as detail) and runs under the executor,
  which emits the span, duration metrics, calls counter and the access log.
- The access log tag is `nats.access`.
- A custom Driver sets `Observe` on `DefaultDriver` to replace the
  direction-scoped OTel observer; otherwise the starter creates one for the
  `go-spring.org/starter-nats/producer` scope.

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `nats: startup connectivity check failed` | Unreachable server or bad auth/TLS | Fix connectivity or credentials; the check runs only with `ping=true`. |
| Publish retried/duplicated | `governance.retry.*` declared | A publish is not idempotent; remove the retry schedule. |
| No rate limit despite governance rules | Publishing through a custom ungoverned path | The raw connection is package-private; only `Publish` is governed. |
| No traces/metrics | `starter-otel` not imported | The executor and connection-state counter ride the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `nats-producer:<name>`, probe over `(*Publisher).Ping` (a flush round trip),
  readiness + startup groups via the collector default (never liveness).
- The raw connection is package-private: the Publisher is the only entry.
- A custom `Driver` replaces only producer connection assembly; governance
  stays one step up, in the Publisher bean.
