# starter-nats

[English](README.md) | [中文](README_CN.md)

`starter-nats` binds [NATS](https://nats.io/) into Go-Spring: a broker-neutral
`messaging.Publisher` bean per outbound instance and a consumer `gs.Server` per
inbound instance.

## Install

```bash
go get go-spring.org/starter-nats
```

```go
import _ "go-spring.org/starter-nats"
```

## Configure

Each direction is its own instance — they never share a bean.

```properties
spring.messaging.publisher.main.backend=nats
spring.messaging.publisher.main.url=nats://127.0.0.1:4222

spring.messaging.consumer.worker.backend=nats
spring.messaging.consumer.worker.url=nats://127.0.0.1:4222
spring.messaging.consumer.worker.topics=demo.pubsub,demo.queue
spring.messaging.consumer.worker.group=workers
```

- `group` is the NATS queue group applied to every topic; it is **required**.
  A plain broadcast subscription is not modelled.
- Two consumer entries with the same `topics` and `group` form competing
  consumers; their deliveries split the load.
- Connection keys: `url`, `name`, `username`/`password`/`token`, `creds-file`,
  `nkey-file`, `tls`, `max-reconnects`, `reconnect-wait`, `connect-timeout`,
  `ping`. The publisher additionally accepts `governance.timeout`,
  `governance.connect-timeout` and `governance.retry.*`.

## Publish

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "demo.pubsub", &messaging.Message{Payload: []byte("hi")})
}
```

## Consume

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    switch topic {
    case "demo.pubsub":
        fmt.Println("pubsub:", string(m.Payload))
    case "demo.queue":
        fmt.Println("queue:", string(m.Payload))
    }
    return nil
}

gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]())
```

## Notes

- Publish/consume declare their operation and run under the connection's
  resilience/observability layer; trace context and the load-test marker ride
  NATS headers.
- The consumer is a `gs.Server`: subscriptions are established after the
  application signals readiness and are drained on shutdown.
