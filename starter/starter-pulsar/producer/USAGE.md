# starter-pulsar producer — Usage Reference

Detailed reference for the outbound Pulsar starter. Overview:
[README.md](README.md). Inbound side: [../consumer](../consumer).
Connection keys, TLS and message mapping are shared with the consumer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.publisher.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.publisher"))`; only entries whose
`backend` is `pulsar` are claimed. Each entry becomes one `messaging.Publisher`
bean. Each instance also registers a readiness/startup health indicator (named
`pulsar-producer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-pulsar/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) fires
        └─ conf.BindByBackend("${spring.messaging.publisher}", "pulsar")
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateProducerClient: ClientOptions (timeouts, auth, TLS) + pulsar.NewClient
  3. common.Probe when ping=true; a failed probe closes the just-built client
     and fails boot
  4. build the governed publish chain over the client

Close (gs destroy)
  close every cached per-topic producer, then the client, then the governance
  executor; the whole Close is guarded by sync.Once, so repeated calls return
  nil without doing anything again.
```

## 2. Published path

`Publish(ctx, topic, msg)`:

1. The publisher resolves the topic's producer, creating and caching it on
   first use (Pulsar binds a producer to one topic).
2. The envelope becomes a `pulsar.ProducerMessage`: payload, headers as
   properties, and the ordering key when non-empty.
3. The OTel propagator injects W3C trace context into the message properties;
   the traffic propagator stamps the load-test marker (both no-ops without
   their instrumentation).
4. The message runs through the publish chain, then the governed send:
   observe → rate limit/breaker → fault → `Producer.Send`.

Retry stays zero (exactly once) by default ON PURPOSE: a send is not
idempotent, so a retry is a second message. A governance `retry.*` rule does not re-send either;
set `retry-writes=true` on the instance to opt in (for sends made idempotent by the caller), and
own that guarantee. The static baseline keys are
top-level (`timeout`, `retry.*`), preserving this backend's
existing configuration shape.

## 3. Configuration keys

All keys live under `spring.messaging.publisher.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `pulsar`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.pulsar.producer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.pulsar.producer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.publisher` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `url` | string | — | **Required**; Pulsar service URL, e.g. `pulsar://127.0.0.1:6650`. |
| `operation-timeout` | duration | `30s` | Timeout for creating producers, subscribing and looking up topics. |
| `connection-timeout` | duration | `5s` | TCP connection budget. |
| `token` | string | "" | JWT token, or a token file path when `token-from-file=true`; must be non-empty when `token-from-file=true`. |
| `token-from-file` | bool | false | Interpret `token` as a file path; binding fails when `token` is empty. |
| `ping` | bool | false | Startup connectivity check: look up `health-check-topic` after the driver returns; failure closes the client and fails boot. |
| `health-check-topic` | string | `persistent://public/default/__health_check` | Topic used by both the startup probe and the runtime health probe. |
| `health` | bool | true | Contribute a readiness/startup indicator (`pulsar-producer:<name>`, probe = `(*Publisher).Ping`). |

Config binding calls `ConnConfig.Validate()`: `token-from-file=true` with an
empty `token`, or only one of `tls-cert-file`/`tls-key-file` set, fails at
binding time.

### 3.2 TLS

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls-trust-certs-file` | string | "" | PEM bundle of trusted CA certificates. |
| `tls-cert-file` / `tls-key-file` | string | "" | mTLS client certificate pair, must be set together (a one-sided pair fails at binding); when both are set they are also wired as a TLS authentication provider. |
| `tls-allow-insecure` | bool | false | Disable server certificate verification (never in production). |
| `tls-validate-hostname` | bool | false | Verify the broker hostname against the certificate. |

### 3.3 Governance baseline

| Key | Type | Default | Behavior |
|---|---|---|---|
| `timeout` | duration | 0 | Static call timeout when no pushed rule names one. |
| `retry.*` | block | none | Static retry schedule; absent = exactly once. Takes effect on sends only with `retry-writes=true`. |
| `retry-writes` | bool | false | Lifts the no-retry guard on sends: only when true does a governance retry re-send; A retry rule without it never re-sends; with it, duplicates are the configurer's responsibility. |

## 4. Governance and observability

- The service label is `pulsar:<url redacted by RedactURL>`. All publisher
  instances over the same URL share limiter/breaker state.
- Each publish declares the operation (`messaging.system=pulsar`,
  `messaging.operation=send`, topic as detail) and runs under the executor,
  which emits the span, duration metrics, calls counter and the access log.
- The access log tag is `pulsar.access`.
- Pulsar has no observe-only interceptor hook wired here; the governance layer
  is applied at the call site, so it is the only place a policy can stop a
  send.

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `pulsar broker probe failed` | Unreachable broker or bad auth/TLS | Fix connectivity or credentials; the probe runs only with `ping=true`. |
| Publish retried/duplicated | `retry.*` declared with `retry-writes=true` | A send is not idempotent; leave `retry-writes=false` or remove the retry schedule. |
| Producer creation fails per topic | Topic does not exist and the broker disallows auto-creation | Create the topic, or enable auto-topic-creation on the broker. |
| No traces/metrics | `starter-otel` not imported | The executor rides the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `pulsar-producer:<name>`, probe over `(*Publisher).Ping`. The SDK has no
  connection ping, so Ping performs a partitioned-topic metadata lookup of
  `health-check-topic` (a broker round trip), bounded by the caller's context
  (one second when no deadline is supplied). The readiness + startup groups
  come from the collector default (never liveness).
- The client and its per-topic producers are package-private: the Publisher is
  the only entry.
- A custom `Driver` replaces only producer client assembly; governance stays one
  step up, in the Publisher bean.
