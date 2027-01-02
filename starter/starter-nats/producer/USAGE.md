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
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateProducerConn: reconnect/timeout handlers, auth, TLS, nats.Connect
     with RetryOnFailedConnect enabled — construction makes one synchronous
     dial bounded by connect-timeout; a failed dial does not fail boot, the
     connection enters the reconnecting state (retrying on
     max-reconnects/reconnect-wait)
  3. common.CheckStartupConnectivity when ping=true: one flush round trip,
     bounded by ping-timeout; a failed check drains the connection and fails
     boot (while disconnected the flush cannot complete and fails at
     ping-timeout)
  4. build the governed chain over the connection, then the publish chain
     (EnsureID + load-test marking) over it

Close (gs destroy)
  the chain head's Release(): the connection drains first, letting in-flight
  subscriptions finish before the socket closes, then the executor closes.
  Close is idempotent: repeated calls return the first result.
```

## 2. Published path

`Publish(ctx, topic, msg)`:

1. The envelope becomes a `nats.Msg`: subject chosen per call, payload, headers,
   and the ordering key in the reserved `x-msg-key` header.
2. The configured OTel propagator injects the attempt's trace context into the
   message headers; the traffic propagator stamps the load-test marker (both
   no-ops without their instrumentation).
3. The message runs through the publish chain, then the governed chain:
   observe → rate limit/breaker → fault → `PublishMsg`.

Retry stays zero (exactly once) by default ON PURPOSE: a publish is not
idempotent, so a retry is a second message. A governance `retry.*` rule does not re-send either;
set `retry-writes=true` on the instance to opt in (for publishes made idempotent by the caller), and
own that guarantee. The static baseline lives under
`governance.*` beside the top-level NATS dial options (`connect-timeout` among them); it holds `timeout` and `retry.*` only.

While the connection is reconnecting, `PublishMsg` returns no error: the message
goes into nats.go's reconnect buffer (8 MB by default) and is sent in order once
connected; a full buffer returns `ErrReconnectBufExceeded` and a closed
connection returns `ErrConnectionClosed`. Messages buffered before a reconnect
are lost if the process exits first, and the governed chain records the buffered
call as a successful publish.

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
| `username` / `password` / `token` | string | "" | Username/password or token auth. All non-empty auth fields append their NATS option in order (username/password, token, creds-file, nkey-file); there is no mutual-exclusion validation — configure one method. |
| `creds-file` / `nkey-file` | string | "" | NATS 2.x credentials / nkey seed. Same independent-option rule as the other auth fields. |
| `max-reconnects` | int | 60 | `-1` means unlimited; also bounds the background retries after a failed initial dial, closing the connection when exhausted. |
| `reconnect-wait` | duration | `2s` | Delay between reconnect attempts; also used for retries after a failed initial dial. |
| `connect-timeout` | duration | `5s` | Initial dial budget; construction always attempts one synchronous dial, and a failure leaves the connection reconnecting instead of failing boot. |
| `ping` | bool | false | Adds an explicit startup probe: one flush round trip after the driver returns, bounded by `ping-timeout`; failure drains the connection and fails boot. A failed dial no longer fails boot (the connection retries in the background); while disconnected the flush cannot complete, so `ping=true` fails boot at `ping-timeout` and `ping=false` boots normally with the outage showing in the health probe and on first use. |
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
| `governance.timeout` | duration | unset | Static call timeout when no pushed rule names one. `PublishMsg` is asynchronous — it buffers inside nats.go and returns without waiting for the server — so a timeout cannot abort a publish already handed off. |
| `governance.retry.*` | block | none | Static retry schedule; absent = exactly once. Takes effect on publishes only with `retry-writes=true`. |
| `retry-writes` | bool | false | Lifts the no-retry guard on publishes: only when true does a governance retry re-send; A retry rule without it never re-sends; with it, duplicates are the configurer's responsibility. |

## 4. Governance and observability

- The service label is `nats:<redacted url>` — the `url` string with URL
  credentials redacted (`RedactURL`, one entry per comma-separated server). It
  is the label outbound governance rules match on; each publisher instance owns
  its own governance chain and circuit-breaker state.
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
| Boot fails `failed to connect nats` | Local option error: malformed URL, unreadable TLS/credentials file, etc. | An unreachable server or a failed auth/TLS handshake no longer fails boot (the connection retries); fix the configuration, or use `ping=true` to stop an unconnected boot. |
| Boot fails `nats: startup connectivity check failed` | The connection is not established, or the server stops answering the flush round trip | Fix connectivity or credentials; this extra check runs only with `ping=true`, and fails at `ping-timeout` while disconnected. |
| Boot succeeds but health fails / publishes are not delivered | The initial dial failed and the connection retries in the background (log: `nats connection created in reconnecting state`), or closed after exhausting `max-reconnects`; publishes during reconnect are buffered and return success | Check server reachability and credentials; set `ping=true` to catch it at boot. |
| Publish retried/duplicated | `governance.retry.*` declared with `retry-writes=true` | A publish is not idempotent; leave `retry-writes=false` or remove the retry schedule. |
| No rate limit despite governance rules | Publishing through a custom ungoverned path | The raw connection is package-private; only `Publish` is governed. |
| No traces/metrics | `starter-otel` not imported | The executor and connection-state counter ride the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `nats-producer:<name>`, probe over `(*Publisher).Ping` (a flush round trip),
  readiness + startup groups via the collector default (never liveness).
- The raw connection is package-private: the Publisher is the only entry.
- A custom `Driver` replaces only producer connection assembly; governance
  stays one step up, in the Publisher bean.
