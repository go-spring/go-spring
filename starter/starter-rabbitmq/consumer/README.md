# starter-rabbitmq consumer

[English](README.md) | [中文](README_CN.md)

The inbound half of the RabbitMQ driver: one `gs.Server` per
`spring.messaging.consumer.<name>` entry, over its own
[amqp091-go](https://github.com/rabbitmq/amqp091-go) connection. The outbound
half is the separate [rabbitmq-producer](../producer) starter; the two share only
the connection config and message identity in [common](../common).

## Installation

```bash
go get go-spring.org/starter-rabbitmq
```

## Quick Start

### 1. Import the consumer starter

```go
import _ "go-spring.org/starter-rabbitmq/consumer"
```

The producer starter is independent: an application that only consumes does
not link the producer.

### 2. Configure

```properties
spring.messaging.consumer.a.backend=rabbitmq
spring.messaging.consumer.a.url=amqp://guest:guest@127.0.0.1:5672/
spring.messaging.consumer.a.topics=orders
```

There is no `group` key: a RabbitMQ queue already IS the consumer group, so
competing consumers arise from several instances consuming the same queue.

### 3. Consume

Provide one `messaging.Handler` bean; every consumer instance injects it by
type and calls it with the queue the message came from. The consumer owns the
channels and delivery loops: it declares+consumes the queues, signals
readiness, starts the delivery loops only after readiness and closes
everything on shutdown.

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, queue string, m *messaging.Message) error {
    fmt.Println(queue, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

A successful handling acks. A handler error or a governance refusal nacks with
requeue so the broker redelivers; a refusal waits first, because RabbitMQ
requeues to the front of the queue.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.consumer`
  becomes an independently configured bean with its own queues.
* **Custom driver**: provide a bean implementing `StarterRabbitMQConsumer.Driver`
  to take over consumer connection assembly (`common.Dial` is the shared
  helper). The bundled `DefaultDriver` is registered unconditionally; an entry
  picks it or a company bean by name via its `driver` key (empty = the single
  `Driver` bean; once the application registers its own, an empty key is an
  error — name the bean in `driver`).
* **Middleware**: an optional `messaging.Middleware` bean is applied around the
  handler.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Consumer).Ping`) unless `health=false`.
* **Reconnect recovery**: if the connection or a delivery stream closes unexpectedly, `Run` logs it and recovers — it redials through the Driver when the connection is dead (fixed 1s retry interval until it succeeds or the consumer stops), then redeclares and resubscribes every queue and restarts the delivery loops; the health probe reports DOWN until recovery completes.
* **Raw escape hatch**: `(*Consumer).Conn()` returns the current raw `*amqp.Connection`; a reconnect swaps it for a fresh connection, so do not hold the old pointer across a drop.
