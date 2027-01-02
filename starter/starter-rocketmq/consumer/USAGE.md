# starter-rocketmq consumer — Usage Reference

Detailed reference for the inbound RocketMQ starter. Overview:
[README.md](README.md). Outbound side: [../producer](../producer). Connection
keys and identity values are shared with the producer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.consumer.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.consumer"))`; only entries whose
`backend` is `rocketmq` are claimed. Each entry becomes one `gs.Server`. Each
instance also registers a readiness/startup health indicator (named
`rocketmq-consumer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-rocketmq/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) fires
        └─ conf.BindByBackend("${spring.messaging.consumer}", "rocketmq")
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

Config binding runs ConnConfig.Validate() first: one-sided access-key/secret-key
fails at binding time and never reaches NewConsumer.

NewConsumer
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreatePushConsumer: consumer options, group, NewPushConsumer (UNSTARTED)
  3. common.Probe when ping=true: TCP sweep of the name servers under
     ping-timeout; failure returns the error directly and does not shut the
     unstarted consumer down (the SDK panics when Shutdown is called on an
     unstarted push consumer)
  4. build the inbound handle; wrap the single application handler with
     recover + optional middleware

Run  — after the readiness signal, Subscribe every topic with selector TAG *
       then Start, and block until ctx is cancelled or Stop is called. Run only
       starts and blocks; the once-guarded cleanup belongs to Stop: cancel the
       wait, call Shutdown on the push consumer only after Start succeeded
       (never on an unstarted consumer), then wait for the batches the SDK
       callback is still handling; a batch the SDK delivers after that is
       handed back for redelivery. Stop is therefore idempotent and returns
       the Shutdown error.
```

## 2. Delivery semantics

Each delivered message runs synchronously on the SDK callback:

1. The load-test marker is restored from the user properties, then the
   producer's W3C trace is extracted so the consumer span nests under it.
2. The delivery runs through the inbound handle: observe → admission (rate
   limit / bulkhead / fault) → handler.
3. Handler success returns `ConsumeSuccess` and acknowledges.
4. A handler failure is logged at Error and returns `ConsumeRetryLater` with
   the error; a governance refusal is logged at Warn and returns
   `ConsumeRetryLater` WITHOUT an error, so a busy instance is never reported as
   a poisoned message. Both ask RocketMQ to redeliver.

The envelope maps `Key` from the KEYS property, `Payload` from the body,
`Headers` from all user properties, and `Timestamp` from `StoreTimestamp`.
Tags are not modelled: the subscription selector is always `TAG *`, and
tag-filtered consumption needs the raw client.

## 3. Configuration keys

All keys live under `spring.messaging.consumer.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `rocketmq`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.rocketmq.consumer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.rocketmq.consumer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.consumer` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `name-servers` | list | — | **Required** (at least one); RocketMQ NameServer addresses. |
| `instance-name` | string | "" | Client instance name; empty = SDK default. |
| `access-key` / `secret-key` | string | "" | ACL credentials; must be set together or both empty, checked by `Validate()` at binding time. |
| `ping` | bool | false | Startup TCP probe: first reachable name server wins, one `ping-timeout` budget for the whole sweep; failure fails boot. |
| `ping-timeout` | duration | `1500ms` | Budget of the TCP-dial probe only (the SDK has no TLS, so there is no TLS handshake, authentication or request). |
| `health` | bool | true | Contribute a readiness/startup indicator (`rocketmq-consumer:<name>`, probe = `(*Consumer).Ping`). |

No TLS key exists. `github.com/apache/rocketmq-client-go/v2` v2.1.2 has no TLS support: it
imports no `crypto/tls` and dials name servers and brokers through
`net.Dialer.DialContext` on a plain TCP connection (`internal/remote/tcp_conn.go`), so the
starter has nothing to expose. `access-key`/`secret-key` are ACL credentials, not transport
security.

### 3.2 Consumer identity

| Key | Type | Default | Behavior |
|---|---|---|---|
| `group` | string | — | **Required**; RocketMQ consumer group (clustering mode, competing consumers). |
| `topics` | list | — | **Required** (at least one); every topic is subscribed in the group, and the handler receives the originating topic. |

## 4. Governance and observability

- The service label is `rocketmq:<comma-joined name-servers>`. Consumer
  instances over the same list share limiter/breaker state.
- Each delivery declares `messaging.system=rocketmq`,
  `messaging.operation=process`, and the topic as detail (never a metric label).
- The access log tag is `rocketmq.access`.

## 5. Health probe

`(*Consumer).Ping` is a bounded TCP dial sweep of the configured name servers,
using the caller's context deadline (one second when none is set). It reports
name-server reachability, not a broker round trip: rocketmq-client-go exposes no
network liveness call on its public `PushConsumer` interface (the interface's
`GetOffsetDiffMap` reads local queues). ACL errors and a dropped broker surface
on first use.

## 6. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `rocketmq name server probe failed on` | Wrong/unreachable `name-servers` | Fix the list; the probe runs only with `ping=true`. |
| Boot fails `access-key and secret-key must be set together` | One-sided ACL key (rejected by `Validate()` at binding time) | Set both or neither. |
| Subscribe fails for a new topic | Route not yet visible on the name server | Create the topic and wait for it to appear before start. |
| Consumer keeps redelivering | Handler returns an error → `ConsumeRetryLater` | Fix the handler; add retry/dead-letter logic inside it. |
| No traces/metrics | `starter-otel` not imported | The inbound handle rides the OTel globals. |
| SDK logs missing | The starter does not bridge rlog | Look at stderr and set `ROCKETMQ_GO_LOG_LEVEL`. |

## 7. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `rocketmq-consumer:<name>`, probe over `(*Consumer).Ping`, readiness + startup
  groups via the collector default (never liveness).
- The raw push consumer is package-private: the Consumer is the only governed
  entry.
- A custom `Driver` replaces only consumer assembly; governance stays one step
  up, in the Consumer bean.
