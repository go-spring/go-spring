# starter-pulsar consumer

[English](README.md) | [中文](README_CN.md)

The inbound half of the Pulsar driver: one `gs.Server` per
`spring.messaging.consumer.<name>` entry, over its own
[pulsar-client-go](https://github.com/apache/pulsar-client-go) client. The
outbound half is the separate [pulsar-producer](../producer) starter; the two
share only the connection config and message mapping in
[common](../common).

## Installation

```bash
go get go-spring.org/starter-pulsar
```

## Quick Start

### 1. Import the consumer starter

```go
import _ "go-spring.org/starter-pulsar/consumer"
```

The producer starter is independent: an application that only consumes does
not link the producer.

### 2. Configure

```properties
spring.messaging.consumer.a.backend=pulsar
spring.messaging.consumer.a.url=pulsar://127.0.0.1:6650
spring.messaging.consumer.a.group=orders-workers
spring.messaging.consumer.a.topics=persistent://public/default/orders,persistent://public/default/payments
```

### 3. Consume

Provide one `messaging.Handler` bean; every consumer instance injects it by
type and calls it with the topic the message came from. The consumer owns the
subscriptions, starts after the application signals readiness and stops on
shutdown.

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

Every configured topic is subscribed under the required `group` as a shared
subscription (competing consumers). Success acks; a governance refusal or a
handler error nacks, so Pulsar redelivers (after the SDK default of about 1
minute; the starter exposes no subscription redelivery or dead-letter policy).

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.consumer`
  becomes an independently configured bean with its own group and topics.
* **Custom driver**: provide a bean implementing
  `StarterPulsarConsumer.Driver` to take over consumer client assembly
  (`common.Dial` is the shared helper). The bundled `DefaultDriver` is
  registered unconditionally; an entry picks it or a company bean by name via
  its `driver` key (empty = the single `Driver` bean; once the application
  registers its own, an empty key is an error — name the bean in `driver`).
* **Middleware**: an optional `messaging.Middleware` bean is applied around the
  handler.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Consumer).Ping`, a topic-metadata round trip) unless `health=false`.

The client is package-private: the Consumer is the only entry.
