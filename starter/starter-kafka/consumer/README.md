# starter-kafka consumer

[English](README.md) | [中文](README_CN.md)

The inbound half of the Kafka driver: one `gs.Server` per
`spring.messaging.consumer.<name>` entry, built on
[twmb/franz-go](https://github.com/twmb/franz-go). The outbound half is the
separate [kafka-producer](../producer) starter; the two share only the
connection config and record mapping in [common](../common).

## Installation

```bash
go get go-spring.org/starter-kafka
```

## Quick Start

### 1. Import the consumer starter

```go
import _ "go-spring.org/starter-kafka/consumer"
```

Importing the producer starter is independent: an application that only
consumes does not link the producer.

### 2. Configure

```properties
spring.messaging.consumer.a.backend=kafka
spring.messaging.consumer.a.brokers=127.0.0.1:9092
spring.messaging.consumer.a.group=hello-group
spring.messaging.consumer.a.topics=hello
```

### 3. Consume

Provide one `messaging.Handler` bean; every consumer instance injects it by
type and calls it with the topic the record came from. The consumer owns a
poll loop, starts after the application signals readiness and stops and closes
its client on shutdown.

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

A record is committed only after the handler succeeds, and only along the
partition's contiguous-success prefix: after a handler error, that record and
the records processed after it on the same partition stay uncommitted and are
redelivered together on the next rebalance/restart (at-least-once, so duplicates
are possible). A governance refusal retries the same record in place. Bounding
a poison record (retry / dead-letter) is the handler's job.

franz-go fixes a client's group and topics at construction, so **use one
consumer entry per logical consumer**.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.consumer`
  becomes an independently configured bean with its own group and topics.
* **Custom driver**: provide a bean implementing
  `StarterKafkaConsumer.Driver` to take over consumer client assembly. The
  bundled `DefaultDriver` is registered unconditionally; an entry picks it or
  a company bean by name via its `driver` key (empty = the single `Driver`
  bean; once the application registers its own, an empty key is an error —
  name the bean in `driver`).
* **Middleware**: an optional `messaging.Middleware` bean is applied around the
  handler.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Consumer).Ping`) unless `health=false`.

The raw `*kgo.Client` is package-private: the Consumer is the only entry, so
there is no ungoverned poll/commit path. `(*Consumer).Ping` is the public
cluster probe for an application-side health indicator.
