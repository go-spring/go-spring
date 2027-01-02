# starter-kafka producer — Usage Reference

Detailed reference for the outbound Kafka starter. Overview:
[README.md](README.md). Inbound side: [../consumer](../consumer).
Connection keys, SASL/TLS and record mapping are shared with the consumer
through [../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.publisher.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.publisher"))`; only entries whose
`backend` is `kafka` are claimed. Each entry becomes one
`messaging.Publisher` bean. Each instance also registers a readiness/startup
health indicator (named `kafka-producer:<name>`) by default; set
`health=false` to keep it out of the aggregated report.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-kafka/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) fires
        └─ conf.BindByBackend("${spring.messaging.publisher}", "kafka")
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreatePublisherClient: seeds + kotel broker-level meter hooks + SASL/TLS + RequiredAcks(AllISR)
  3. common.Probe when ping=true; a failed probe closes the client and fails boot
  4. build the governed chain over the raw client; build the publish chain
     (EnsureID + load-test marking) over it

Close (gs destroy)
  Flush with a 10s budget → Close. A flush failure is logged as ERROR (buffered
  records may be LOST) and returned from the destroy hook. Close is idempotent:
  repeated calls return the first result without touching the client again.
```

## 2. Published path

`Publish(ctx, topic, msg)`:

1. The envelope becomes a `kgo.Record`: topic chosen per call, `Value` =
   payload, headers mapped, `Key` only when non-empty. The message timestamp is
   not mapped — the broker stamps the record.
2. The produce chain injects the attempt's trace context into record headers
   with the configured OTel propagator (so a retry carries its own producer
   span); the traffic propagator stamps the load-test marker (both no-ops
   without their instrumentation).
3. The record runs through the publish chain, then the governed chain:
   observe → rate limit/breaker → fault → the raw client's synchronous
   `ProduceSync`. The broker's ack or error is returned to the caller.

`ProduceSync(ctx, recs...)` is the raw-record entry: it still rides the governed
chain, but skips the envelope preparation layers. An empty batch declares no
topic. A batch whose records mix topics also declares no topic — the operation
is attributed to one topic only when every record shares it.

Defaults are deliberate:

- `RequiredAcks=AllISRAcks` plus franz-go's idempotent producer; batch and
  compression stay at franz-go defaults.
- Retry is zero (exactly once): a produce is not idempotent, so a retry is a
  second message. A governance `retry.*` rule does not re-send either; set `retry-writes=true` on the
  instance to opt in (for publishes made idempotent by the caller), and own that guarantee.

## 3. Configuration keys

All keys live under `spring.messaging.publisher.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `kafka`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.kafka.producer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.kafka.producer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.publisher` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `brokers` | string | — | **Required**; CSV of seed brokers, e.g. `host1:9092,host2:9092`. The client learns the full cluster itself. |
| `ping` | bool | false | Startup probe: one `Ping` under `ping-timeout` after the driver returns the client. Unreachable brokers fail boot instead of the first produce. |
| `ping-timeout` | duration | `1500ms` | Budget of the one startup probe (dial, TLS handshake, auth, trivial request). |
| `health` | bool | true | Contribute a readiness/startup indicator (`kafka-producer:<name>`, probe = `(*Publisher).Ping`). `false` keeps this instance out of the aggregated report. |

### 3.2 SASL

| Key | Type | Default | Behavior |
|---|---|---|---|
| `sasl.enabled` | bool | false | Enable SASL. |
| `sasl.mechanism` | string | `plain` | `plain`, `scram-sha-256`, `scram-sha-512` (case-insensitive). |
| `sasl.username` / `sasl.password` | string | "" | Required when SASL is enabled. |

### 3.3 TLS

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls.enabled` | bool | false | Enable transport encryption. |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client certificate pair. |
| `tls.ca-file` | string | "" | CA used to verify the broker. |
| `tls.server-name` | string | "" | SNI / verification name. |
| `tls.insecure-skip-verify` | bool | false | Skip verification (never in production). |

### 3.4 Produce policy baseline

| Key | Type | Default | Behavior |
|---|---|---|---|
| `timeout` | duration | unset | Static call timeout for synchronous produces when no pushed rule names one. |
| `retry.*` | block | none | Static retry schedule; absent = exactly once. Takes effect on publishes only with `retry-writes=true`. |
| `retry-writes` | bool | false | Lifts the no-retry guard on publishes (the topic is set by the call, the config is per instance): only when true does a governance `retry.*` re-send; A retry rule without it never re-sends, while with it duplicates are the configurer's responsibility. |

The pushed governance document can override this baseline per service label.

## 4. Governance and observability

- The service label is `kafka:<brokers>` — exactly the `brokers` string. It is
  the label outbound governance rules match on; each publisher instance owns its
  own governance chain and circuit-breaker state.
- Each produce declares the operation (`messaging.system=kafka`,
  `messaging.operation=send`, topic as detail) and runs under the executor,
  which emits the span, duration metrics, calls counter and the access log.
- The access log tag is `kafka.access`; the level follows the outcome (failure
  Warn, success-with-topic Debug, success-without-topic Info).
- kotel's meter emits broker-level connection metrics only (connects,
  disconnects and bytes read/written on the wire). Its tracer and per-record
  counters are disabled, so traces and per-call metrics come from the framework
  produce operation alone.

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `failed to ping kafka` | Unreachable brokers, wrong SASL/TLS | Fix connectivity or credentials; the probe runs only with `ping=true`. |
| Boot fails `unsupported kafka sasl mechanism` | Enum typo | Use `plain`, `scram-sha-256` or `scram-sha-512`. |
| Produce retried/duplicated | `retry.*` declared with `retry-writes=true` | A produce is not idempotent; leave `retry-writes=false` or remove the retry schedule. |
| No rate limit despite governance rules | Calling the raw client directly | The raw `*kgo.Client` is package-private; only `Publish`/`ProduceSync` on the Publisher are governed. |
| No traces/metrics | `starter-otel` not imported | The executor and kotel broker metrics ride the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `kafka-producer:<name>`, probe over `(*Publisher).Ping`, readiness + startup
  groups (never liveness — a broker outage must not restart the pod).
- The raw client is package-private: the Publisher is the only entry, so there
  is no ungoverned produce path.
- A custom `Driver` replaces only producer client assembly; governance stays one
  step up, in the Publisher bean.
