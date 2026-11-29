# starter-pulsar

[English](README.md) | [中文](README_CN.md)

`starter-pulsar` binds [Apache Pulsar](https://pulsar.apache.org/) into Go-Spring:
a broker-neutral `messaging.Publisher` bean per outbound instance and a consumer
`gs.Server` per inbound instance.

## Install

```bash
go get go-spring.org/starter-pulsar
```

```go
import _ "go-spring.org/starter-pulsar"
```

## Configure

Each direction is its own instance — they never share a bean.

```properties
spring.messaging.publisher.b.backend=pulsar
spring.messaging.publisher.b.url=pulsar://127.0.0.1:6650

spring.messaging.consumer.a.backend=pulsar
spring.messaging.consumer.a.url=pulsar://127.0.0.1:6650
spring.messaging.consumer.a.group=hello-sub
spring.messaging.consumer.a.topics=hello
```

- `group` is the Pulsar subscription name (a shared subscription), required.
- Connection keys: `url`, `operation-timeout`, `connection-timeout`, `token`,
  `token-from-file`, `tls-*`, `ping`, `health-check-topic`. The publisher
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

Pulsar binds a producer to one topic, so one producer is created lazily per
topic and cached.

## Consume

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]())
```

## Notes

- Publish/consume declare their operation and run under the connection's
  resilience/observability layer; trace context and the load-test marker ride
  message properties.
- A handler failure or governance refusal nacks so Pulsar redelivers.
