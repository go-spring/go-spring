# starter-mqtt

[English](README.md) | [中文](README_CN.md)

`starter-mqtt` binds MQTT 5 (via `paho.golang/autopaho`) into Go-Spring: a
broker-neutral `messaging.Publisher` bean per outbound instance and a consumer
`gs.Server` per inbound instance.

## Install

```bash
go get go-spring.org/starter-mqtt
```

```go
import _ "go-spring.org/starter-mqtt"
```

## Configure

Each direction is its own instance — they never share a bean.

```properties
spring.messaging.publisher.a.backend=mqtt
spring.messaging.publisher.a.broker=tcp://127.0.0.1:1883

spring.messaging.consumer.a.backend=mqtt
spring.messaging.consumer.a.broker=tcp://127.0.0.1:1883
spring.messaging.consumer.a.topics=go-spring/hello
```

- `group` maps onto an MQTT 5 shared subscription (`$share/<group>/<topic>`);
  empty is a plain subscription. It must not contain `/`.
- Connection keys: `broker`, `client-id`, `username`/`password`, `clean-session`,
  `keep-alive`, `connect-timeout`, `tls`.

## Publish

```go
type Service struct {
    Pub messaging.Publisher `autowire:"a"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "go-spring/hello", &messaging.Message{Payload: []byte("value")})
}
```

Published at QoS 1.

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

- Headers (including W3C trace context) and Key ride MQTT 5 user properties.
- MQTT has no application-level nack: a handler failure is logged rather than
  redelivered. Session/clean-start semantics follow the connection config.
