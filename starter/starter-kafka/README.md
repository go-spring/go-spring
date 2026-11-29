# starter-kafka

[English](README.md) | [中文](README_CN.md)

`starter-kafka` provides a Kafka client wrapper based on
github.com/twmb/franz-go for Go-Spring applications.

## Installation

```bash
go get go-spring.org/starter-kafka
```

## Quick Start

### 1. Import the `starter-kafka` Package

```go
import _ "go-spring.org/starter-kafka"
```

### 2. Configure

Declare each direction as its own instance: an outbound one under
`spring.messaging.publisher.<name>` and an inbound one under
`spring.messaging.consumer.<name>`. The two never share a bean.

```properties
spring.messaging.publisher.b.backend=kafka
spring.messaging.consumer.a.backend=kafka

spring.messaging.publisher.b.brokers=127.0.0.1:9092

spring.messaging.consumer.a.brokers=127.0.0.1:9092
spring.messaging.consumer.a.group=hello-group
spring.messaging.consumer.a.topics=hello
```

### 3. Publish

Inject the outbound bean by instance name and send to a topic chosen per
call. It declares each operation, runs it under the governance layer (rate
limit, breaker, fault) and emits the `messaging.*` metrics, span and access log.

```go
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Payload: []byte("value")})
}
```

### 4. Consume

Provide one `messaging.Handler` bean; every consumer instance injects it by type
and calls it with the topic it came from. The consumer is a `gs.Server` the
framework starts, and drains on shutdown.

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]())
```

franz-go fixes a client's consume topics and group at construction, and one
client is a single consumer, so **use one consumer entry per logical consumer**.
Trace context rides record headers via the kotel hooks, so with starter-otel a
trace links producer to consumer.

The raw `*kgo.Client` is package-private: the messaging Publisher/Consumer are the
only entries, so there is no ungoverned path. Kafka capabilities this driver does
not model (transactions, the admin API, custom poll semantics) are not exposed.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.publisher|consumer`
  becomes an independently configured bean; inject them by name to talk to
  different clusters or consumer groups.
