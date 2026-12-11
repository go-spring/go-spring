# starter-rocketmq producer

[English](README.md) | [中文](README_CN.md)

The outbound half of the RocketMQ driver: one `messaging.Publisher` bean per
`spring.messaging.publisher.<name>` entry, over its own
[rocketmq-client-go](https://github.com/apache/rocketmq-client-go) producer.
The inbound half is the separate [rocketmq-consumer](../consumer) starter; the
two share only the connection config and identity values in [common](../common).

## Installation

```bash
go get go-spring.org/starter-rocketmq
```

## Quick Start

### 1. Import the producer starter

```go
import _ "go-spring.org/starter-rocketmq/producer"
```

The consumer starter is independent: an application that only publishes does
not link the consumer.

### 2. Configure

```properties
spring.messaging.publisher.main.backend=rocketmq
spring.messaging.publisher.main.name-servers=127.0.0.1:9876
```

### 3. Publish

Inject the bean by instance name and send to a topic chosen per call:

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "orders", &messaging.Message{
        Key:     "order-42",
        Payload: []byte(`{"id":42}`),
        Headers: map[string]string{"from": "demo"},
    })
}
```

Each publish declares its operation, runs through the governance chain
(observe → rate limit/breaker → fault) and emits the `messaging.*` span,
metrics and access log. W3C trace context rides the message user properties.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.publisher`
  becomes an independently configured bean; inject by name to reach different
  clusters.
* **Custom driver**: provide a bean implementing
  `StarterRocketMQProducer.Driver` to take over producer assembly
  (`DefaultDriver.DialProducer` is the shared base). The bundled `DefaultDriver`
  is registered unconditionally; an entry picks it or a company bean by name
  via its `driver` key (empty = the single `Driver` bean; once the application
  registers its own, an empty key is an error — name the bean in `driver`).
* **Chain customization**: `(*Publisher).SetPublishWrapper` installs a layer
  over the publish chain at build time.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Publisher).Ping`) unless `health=false`.
* **Escape hatch**: inject the `Driver` bean and call `CreateProducer` for SDK
  features this abstraction does not model (transactions, one-way sends, ...);
  such producers are not governed by the starter.

The raw producer is package-private: the Publisher is the only governed entry.
RocketMQ SDK logs stay on the SDK's own logger (stderr; set
`ROCKETMQ_GO_LOG_LEVEL`), not in go-spring's log pipeline.
