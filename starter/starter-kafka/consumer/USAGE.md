# starter-kafka consumer — Usage Reference

Detailed reference for the inbound Kafka starter. Overview:
[README.md](README.md). Outbound side: [../producer](../producer).
Connection keys, SASL/TLS and record mapping are shared with the producer
through [../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.consumer.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.consumer"))`; only entries whose
`backend` is `kafka` are claimed. Each entry becomes one `gs.Server`.
Each instance also registers a readiness/startup health indicator (named
`kafka-consumer:<name>`, probe = `(*Consumer).Ping`) by default; set
`health=false` to keep it out of the aggregated report. The raw client stays
private, but the cluster probe is public, so a consumer-only app needs no
producer import.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-kafka/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) fires
        └─ conf.BindByBackend("${spring.messaging.consumer}", "kafka")
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

NewConsumer
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateConsumerClient: seeds + kotel broker-level meter hooks + SASL/TLS + consumer group,
     topics and AutoCommitMarks — group/topics are fixed at construction
  3. common.Probe when ping=true; a failed probe closes the client and fails boot
  4. build the inbound handle (observe → admission → handler); wrap the single
     application handler with recover + optional middleware

Run  — waits for the readiness signal, then polls until ctx is cancelled or
       Stop is called. Run only starts and blocks; the once-guarded cleanup belongs to Stop: stop the
       poll loop and close the client; Stop is therefore idempotent. It returns
       nil because the client has no close error.
```

## 2. Delivery semantics

Each polled record is processed synchronously on the poll loop:

1. The configured OTel propagator extracts the trace context from record
   headers; the traffic propagator restores the load-test marker.
2. The delivery runs through the inbound handle: observe → admission (rate
   limit / bulkhead / fault) → handler.
3. On success the record is **marked** for commit (`AutoCommitMarks`). Only
   marked records advance the offset, and only along the contiguous-success
   prefix: once a record on a partition fails, the records after it are no
   longer marked even when handled, so the commit point stops at the first
   failure.
4. A governance refusal holds and retries the same record in place, with a wait
   bounded between 500ms and 5s; it is never committed.
5. A handler error leaves that record unmarked, and the records processed after
   it on the same partition are not marked either, so both are redelivered on
   the next rebalance/restart (at-least-once, duplicates possible). Bounding a
   poison record (retry / dead-letter) is the handler's job — silently dropping
   it would make the same handler behave differently here than on every other
   broker.

The record mapping preserves Key, Payload, Headers and the broker-stamped
timestamp. A header colliding with the configured propagator's trace keys or
the load-test marker is overwritten during extraction.

Group and topics are fixed at client construction, so one consumer bean is one
group; use one entry per logical consumer.

## 3. Configuration keys

All keys live under `spring.messaging.consumer.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `kafka`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.kafka.consumer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.kafka.consumer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.consumer` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `brokers` | string | — | **Required**; CSV of seed brokers. |
| `ping` | bool | false | Startup probe: one `Ping` under `ping-timeout` after the driver returns the client. |
| `ping-timeout` | duration | `1500ms` | Budget of the one startup probe. |
| `health` | bool | true | Contribute a readiness/startup indicator (`kafka-consumer:<name>`, probe = `(*Consumer).Ping`). `false` keeps this instance out of the aggregated report. |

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

### 3.4 Consumer identity

| Key | Type | Default | Behavior |
|---|---|---|---|
| `group` | string | — | **Required**; consumer group id, fixed at construction. |
| `topics` | list | — | **Required** (at least one); every record from every topic is delivered to the single handler, tagged with its topic. |

## 4. Governance and observability

- The service label is `kafka:<brokers>` — exactly the `brokers` string. It is
  the label inbound governance rules match on. Inbound admission applies rate
  limiting, bulkhead and fault injection; circuit breaking is outbound-only.
- Each delivered record declares the operation (`messaging.system=kafka`,
  `messaging.operation=process`, topic as detail) and runs under the inbound
  handle, which emits the span, duration metrics, active-request gauge and the
  access log.
- The access log tag is `kafka.access`.
- kotel's meter emits broker-level connection metrics only (connects,
  disconnects and bytes read/written on the wire). Its tracer and per-record
  counters are disabled, so each record emits exactly one framework span.

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `failed to ping kafka` | Unreachable brokers, wrong SASL/TLS | Fix connectivity or credentials; the probe runs only with `ping=true`. |
| Boot fails `unsupported kafka sasl mechanism` | Enum typo | Use `plain`, `scram-sha-256` or `scram-sha-512`. |
| Same record redelivered forever | Handler always fails | Bound retries in the handler (`messaging.Retry` / `messaging.DeadLetter`). |
| Records never committed | Handler returned an error | Only successful handling marks the record for commit. |
| No traces/metrics | `starter-otel` not imported | The inbound handle and kotel broker metrics ride the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `kafka-consumer:<name>`, probe over `(*Consumer).Ping`, readiness + startup
  groups (never liveness — a broker outage must not restart the pod). The probe
  is a cluster-level reachability check, not a delivery signal.
- The raw client is package-private: the Consumer is the only entry, so there
  is no ungoverned poll/commit path.
- A custom `Driver` replaces only consumer client assembly; governance stays one
  step up, in the Consumer bean.
