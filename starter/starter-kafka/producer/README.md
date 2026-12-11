# starter-kafka producer

[English](README.md) | [中文](README_CN.md)

The outbound half of the Kafka driver: one `messaging.Publisher` bean per
`spring.messaging.publisher.<name>` entry, built on
[twmb/franz-go](https://github.com/twmb/franz-go). The inbound half is the
separate [kafka-consumer](../consumer) starter; the two share only the
connection config and record mapping in [common](../common).

## Installation

```bash
go get go-spring.org/starter-kafka
```

## Quick Start

### 1. Import the producer starter

```go
import _ "go-spring.org/starter-kafka/producer"
```

Importing the consumer starter is independent: an application that only
produces does not link the consumer.

### 2. Configure

```properties
spring.messaging.publisher.b.backend=kafka
spring.messaging.publisher.b.brokers=127.0.0.1:9092
```

### 3. Publish

Inject the bean by instance name and send to a topic chosen per call:

```go
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Payload: []byte("value")})
}
```

Each produce declares its operation, runs through the governance chain
(observe → rate limit/breaker → fault) and emits the `messaging.*` span,
metrics and access log. A produce is synchronous: the broker's ack or error is
returned to the caller.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.publisher`
  becomes an independently configured bean; inject by name to reach different
  clusters.
* **Custom driver**: provide a bean implementing
  `StarterKafkaProducer.Driver` to take over producer client assembly. The
  bundled `DefaultDriver` is registered unconditionally; an entry picks it or
  a company bean by name via its `driver` key (empty = the single `Driver`
  bean; once the application registers its own, an empty key is an error —
  name the bean in `driver`).
* **Chain customization**: `(*Publisher).SetPublishWrapper` installs a layer
  over the produce chain at build time.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Publisher).Ping`) unless `health=false`.

The raw `*kgo.Client` is package-private: the Publisher is the only entry, so
there is no ungoverned produce path.
