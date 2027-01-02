# starter-rabbitmq producer

[English](README.md) | [中文](README_CN.md)

The outbound half of the RabbitMQ driver: one `messaging.Publisher` bean per
`spring.messaging.publisher.<name>` entry, over its own
[amqp091-go](https://github.com/rabbitmq/amqp091-go) connection. The inbound half
is the separate [rabbitmq-consumer](../consumer) starter; the two share only the
connection config and message identity in [common](../common).

## Installation

```bash
go get go-spring.org/starter-rabbitmq
```

## Quick Start

### 1. Import the producer starter

```go
import _ "go-spring.org/starter-rabbitmq/producer"
```

The consumer starter is independent: an application that only publishes does
not link the consumer.

### 2. Configure

```properties
spring.messaging.publisher.main.backend=rabbitmq
spring.messaging.publisher.main.url=amqp://guest:guest@127.0.0.1:5672/
```

### 3. Publish

Inject the bean by instance name and send to a queue chosen per call:

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Payload: []byte("value")})
}
```

The topic maps to a queue name and is sent through the default exchange; one
channel is opened lazily per topic, inside the governed call. Each publish
declares its operation, runs through the governance chain (observe → rate
limit/breaker → fault) and emits the `messaging.*` span, metrics and access
log, a channel that cannot be opened included.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.publisher`
  becomes an independently configured bean; inject by name to reach different
  brokers or virtual hosts.
* **Custom driver**: provide a bean implementing `StarterRabbitMQProducer.Driver`
  to take over producer connection assembly (`common.Dial` is the shared
  helper). The bundled `DefaultDriver` is registered unconditionally; an entry
  picks it or a company bean by name via its `driver` key (empty = the single
  `Driver` bean; once the application registers its own, an empty key is an
  error — name the bean in `driver`).
* **Chain customization**: `(*Publisher).SetPublishWrapper` installs a layer
  over the publish chain at build time.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Publisher).Ping`) unless `health=false`.
* **Reconnect recovery**: a background supervisor watches for connection loss; it drops the cached channels and redials through the Driver (fixed 1s retry interval until it succeeds or `Close`), after which later `Publish` calls succeed again. Publishes during the outage fail (a publish still runs once, never silently re-sent).
* **Raw escape hatch**: `(*Publisher).Conn()` returns the current raw
  `*amqp.Connection`, reachable for exchanges, custom routing and publisher
  confirms; publishing through it bypasses the chain. A reconnect swaps it for a
  fresh connection, so do not hold the old pointer across a drop.
