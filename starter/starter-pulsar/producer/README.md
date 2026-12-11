# starter-pulsar producer

[English](README.md) | [中文](README_CN.md)

The outbound half of the Pulsar driver: one `messaging.Publisher` bean per
`spring.messaging.publisher.<name>` entry, over its own
[pulsar-client-go](https://github.com/apache/pulsar-client-go) client. The
inbound half is the separate [pulsar-consumer](../consumer) starter; the two
share only the connection config and message mapping in
[common](../common).

## Installation

```bash
go get go-spring.org/starter-pulsar
```

## Quick Start

### 1. Import the producer starter

```go
import _ "go-spring.org/starter-pulsar/producer"
```

The consumer starter is independent: an application that only publishes does
not link the consumer.

### 2. Configure

```properties
spring.messaging.publisher.main.backend=pulsar
spring.messaging.publisher.main.url=pulsar://127.0.0.1:6650
```

### 3. Publish

Inject the bean by instance name and send to a topic chosen per call:

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "persistent://public/default/orders",
        &messaging.Message{Payload: []byte("value")})
}
```

Pulsar binds a producer to one topic, so the publisher creates one producer
lazily per topic and caches it. Each publish declares its operation, runs
through the governance chain (observe → rate limit/breaker → fault) and emits
the `messaging.*` span, metrics and access log.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.publisher`
  becomes an independently configured bean; inject by name to reach different
  clusters.
* **Custom driver**: provide a bean implementing
  `StarterPulsarProducer.Driver` to take over producer client assembly
  (`common.Dial` is the shared helper). The bundled `DefaultDriver` is
  registered unconditionally; an entry picks it or a company bean by name via
  its `driver` key (empty = the single `Driver` bean; once the application
  registers its own, an empty key is an error — name the bean in `driver`).
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Publisher).Ping`, a topic-metadata round trip) unless `health=false`.

The client and its per-topic producers are package-private: the Publisher is
the only entry, so there is no ungoverned publish path.
