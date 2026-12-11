# starter-rocketmq consumer

[English](README.md) | [中文](README_CN.md)

The inbound half of the RocketMQ driver: one `gs.Server` per
`spring.messaging.consumer.<name>` entry, over its own
[rocketmq-client-go](https://github.com/apache/rocketmq-client-go) push
consumer. The outbound half is the separate [rocketmq-producer](../producer)
starter; the two share only the connection config and identity values in
[common](../common).

## Installation

```bash
go get go-spring.org/starter-rocketmq
```

## Quick Start

### 1. Import the consumer starter

```go
import _ "go-spring.org/starter-rocketmq/consumer"
```

The producer starter is independent: an application that only consumes does
not link the producer.

### 2. Configure

```properties
spring.messaging.consumer.a.backend=rocketmq
spring.messaging.consumer.a.name-servers=127.0.0.1:9876
spring.messaging.consumer.a.group=orders-workers
spring.messaging.consumer.a.topics=orders,orders-retry
```

### 3. Consume

Provide one `messaging.Handler` bean; every consumer instance injects it by type
and calls it with the topic the message came from. The consumer owns the push
consumer: it subscribes every topic after the application signals readiness,
starts, and shuts down on `Stop`.

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

A handler error (or a governance refusal) returns `ConsumeRetryLater`, so
RocketMQ redelivers the message; success acknowledges it. Bounding a poison
message (retry / dead-letter) is the handler's job.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.consumer`
  becomes an independently configured bean with its own group and topics.
* **Custom driver**: provide a bean implementing
  `StarterRocketMQConsumer.Driver` to take over consumer assembly
  (`DefaultDriver.DialPushConsumer` is the shared base). The bundled
  `DefaultDriver` is registered unconditionally; an entry picks it or a
  company bean by name via its `driver` key (empty = the single `Driver` bean;
  once the application registers its own, an empty key is an error — name the
  bean in `driver`).
* **Middleware**: an optional `messaging.Middleware` bean is applied around the
  handler.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Consumer).Ping`) unless `health=false`.
* **Escape hatch**: inject the `Driver` bean and call `CreatePushConsumer` for
  SDK features this abstraction does not model (pull consumption, orderly
  consumption, tag expressions, ...); such consumers are not governed by the
  starter.

The raw push consumer is package-private: the Consumer is the only governed
entry. RocketMQ SDK logs stay on the SDK's own logger (stderr; set
`ROCKETMQ_GO_LOG_LEVEL`), not in go-spring's log pipeline.
