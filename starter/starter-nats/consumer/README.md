# starter-nats consumer

[English](README.md) | [中文](README_CN.md)

The inbound half of the NATS driver: one `gs.Server` per
`spring.messaging.consumer.<name>` entry, over its own
[nats.go](https://github.com/nats-io/nats.go) connection. The outbound half is
the separate [nats-producer](../producer) starter; the two share only the
connection config and message mapping in [common](../common).

## Installation

```bash
go get go-spring.org/starter-nats
```

## Quick Start

### 1. Import the consumer starter

```go
import _ "go-spring.org/starter-nats/consumer"
```

The producer starter is independent: an application that only consumes does
not link the producer.

### 2. Configure

```properties
spring.messaging.consumer.a.backend=nats
spring.messaging.consumer.a.url=nats://127.0.0.1:4222
spring.messaging.consumer.a.group=orders-workers
spring.messaging.consumer.a.topics=orders.created,orders.paid
```

### 3. Consume

Provide one `messaging.Handler` bean; every consumer instance injects it by
type and calls it with the subject the message came from. The consumer owns the
subscriptions, starts after the application signals readiness and drains on
shutdown.

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

Every configured consumer joins the required queue group (competing
consumers). Core NATS has no application-level nack: a governance refusal is
logged and the message is dropped; a handler error is logged and not redelivered.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.consumer`
  becomes an independently configured bean with its own group and topics.
* **Custom driver**: provide a bean implementing `StarterNATSConsumer.Driver`
  to take over consumer connection assembly (`common.Dial` is the shared
  helper). The bundled `DefaultDriver` is registered unconditionally; an entry
  picks it or a company bean by name via its `driver` key (empty = the single
  `Driver` bean; once the application registers its own, an empty key is an
  error — name the bean in `driver`).
* **Middleware**: an optional `messaging.Middleware` bean is applied around the
  handler.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Consumer).Ping`) unless `health=false`.

The raw connection is package-private: the Consumer is the only entry.
