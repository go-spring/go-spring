# starter-nats producer

[English](README.md) | [中文](README_CN.md)

The outbound half of the NATS driver: one `messaging.Publisher` bean per
`spring.messaging.publisher.<name>` entry, over its own
[nats.go](https://github.com/nats-io/nats.go) connection. The inbound half is
the separate [nats-consumer](../consumer) starter; the two share only the
connection config and message mapping in [common](../common).

## Installation

```bash
go get go-spring.org/starter-nats
```

## Quick Start

### 1. Import the producer starter

```go
import _ "go-spring.org/starter-nats/producer"
```

The consumer starter is independent: an application that only publishes does
not link the consumer.

### 2. Configure

```properties
spring.messaging.publisher.main.backend=nats
spring.messaging.publisher.main.url=nats://127.0.0.1:4222
```

### 3. Publish

Inject the bean by instance name and send to a subject chosen per call:

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "orders.created", &messaging.Message{Payload: []byte("value")})
}
```

Each publish declares its operation, runs through the governance chain
(observe → rate limit/breaker → fault) and emits the `messaging.*` span,
metrics and access log.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.publisher`
  becomes an independently configured bean; inject by name to reach different
  servers.
* **Custom driver**: provide a bean implementing `StarterNATSProducer.Driver`
  to take over producer connection assembly (`common.Dial` is the shared
  helper). The bundled `DefaultDriver` is registered unconditionally; an entry
  picks it or a company bean by name via its `driver` key (empty = the single
  `Driver` bean; once the application registers its own, an empty key is an
  error — name the bean in `driver`).
* **Chain customization**: `(*Publisher).SetPublishWrapper` installs a layer
  over the publish chain at build time.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Publisher).Ping`) unless `health=false`.

The raw connection is package-private: the Publisher is the only entry, so
there is no ungoverned publish path.
