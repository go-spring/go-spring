# starter-rocketmq

[English](README.md) | [中文](README_CN.md)

`starter-rocketmq` binds [RocketMQ](https://rocketmq.apache.org/) into Go-Spring:
a broker-neutral `messaging.Publisher` bean per outbound instance and a consumer
`gs.Server` per inbound instance. Each direction bean owns the raw SDK object it
was built over.

## Install

```bash
go get go-spring.org/starter-rocketmq
```

```go
import _ "go-spring.org/starter-rocketmq"
```

## Configure

Each direction is its own instance — they never share a bean.

```properties
spring.messaging.publisher.b.backend=rocketmq
spring.messaging.publisher.b.name-servers=127.0.0.1:9876

spring.messaging.consumer.a.backend=rocketmq
spring.messaging.consumer.a.name-servers=127.0.0.1:9876
spring.messaging.consumer.a.group=hello-group
spring.messaging.consumer.a.topics=hello
```

- `group` is the RocketMQ consumer group (clustering mode), required.
- Connection keys: `name-servers`, `instance-name`, `access-key`/`secret-key`
  (set together), `ping`. The publisher additionally accepts `timeout`,
  `connect-timeout` and `retry.*`.

## Publish

```go
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Key: "k1", Payload: []byte("value")})
}
```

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

There is no shared wrapper bean. For pull consumers, orderly consumption,
transactions and other RocketMQ features the abstraction does not model, build
the SDK objects yourself (`rocketmq.NewProducer` / `rocketmq.NewPushConsumer`) or
inject the `StarterRocketmq.Driver` bean and call `CreateProducer` /
`CreatePushConsumer`. Such objects are not governed or instrumented by this
starter.

## Notes

- Each publish declares its operation and runs under the connection's outbound
  executor; each delivery runs through the inbound handle (observe → admission →
  handler). W3C trace context and the load-test marker ride message user properties.
- A handler failure (or governance refusal) asks RocketMQ to redeliver later.
- RocketMQ SDK logs stay on the SDK's own logger (stderr; level from
  `ROCKETMQ_GO_LOG_LEVEL`), not in go-spring's log pipeline.
