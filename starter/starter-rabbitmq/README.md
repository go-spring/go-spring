# starter-rabbitmq

[English](README.md) | [中文](README_CN.md)

`starter-rabbitmq` binds [RabbitMQ](https://www.rabbitmq.com/) into Go-Spring: a
broker-neutral `messaging.Publisher` bean per outbound instance and a consumer
`gs.Server` per inbound instance, plus the raw `*amqp.Connection` escape hatch.

## Install

```bash
go get go-spring.org/starter-rabbitmq
```

```go
import _ "go-spring.org/starter-rabbitmq"
```

## Configure

Each direction is its own instance — they never share a bean.

```properties
spring.messaging.publisher.b.backend=rabbitmq
spring.messaging.publisher.b.url=amqp://guest:guest@127.0.0.1:5672/

spring.messaging.consumer.a.backend=rabbitmq
spring.messaging.consumer.a.url=amqp://guest:guest@127.0.0.1:5672/
spring.messaging.consumer.a.topics=hello
```

- There is no `group`: a RabbitMQ queue already IS the consumer group; competing
  consumers arise from several entries sharing a queue.
- Connection keys: `url`, `vhost`, `heartbeat`, `tls`, `ping`. The publisher
  additionally accepts `timeout`, `connect-timeout` and `retry.*`.

## Publish

```go
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Payload: []byte("value")})
}
```

The topic maps to a queue name; it is sent through the default exchange, and one
channel is opened lazily per topic.

## Consume

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]())
```

## Escape hatch

The raw `*amqp.Connection` is reachable through the concrete beans
(`Pub.Conn`) for exchanges, custom routing, QoS, publisher confirms and
other AMQP features the abstraction does not model.

## Notes

- Publish/consume declare their operation and run under the connection's
  resilience/observability layer; trace context and the load-test marker ride AMQP
  headers.
- A handler failure or governance refusal nacks with requeue so the broker
  redelivers.
