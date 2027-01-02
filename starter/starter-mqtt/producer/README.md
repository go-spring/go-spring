# starter-mqtt producer

[English](README.md) | [中文](README_CN.md)

The outbound half of the MQTT 5 driver: one `messaging.Publisher` bean per
`spring.messaging.publisher.<name>` entry, over its own
[paho.golang/autopaho](https://github.com/eclipse/paho.golang) connection. The
inbound half is the separate [mqtt-consumer](../consumer) starter; the two share
only the connection config and message conventions in [common](../common).

## Installation

```bash
go get go-spring.org/starter-mqtt
```

## Quick Start

### 1. Import the producer starter

```go
import _ "go-spring.org/starter-mqtt/producer"
```

The consumer starter is independent: an application that only publishes does
not link the consumer.

### 2. Configure

```properties
spring.messaging.publisher.main.backend=mqtt
spring.messaging.publisher.main.broker=tcp://127.0.0.1:1883
```

### 3. Publish

Inject the bean by instance name and send to a topic chosen per call:

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "sensors/temp", &messaging.Message{Payload: []byte("21.5")})
}
```

Each publish is sent at QoS 1, declares its operation, runs through the
governance chain (observe → rate limit/breaker → fault) and emits the
`messaging.*` span, metrics and access log.

## Client IDs

MQTT brokers allow only one live session per client id. If a producer and a
consumer in one process (or two replicas) share the same `client-id`, the broker
evicts one connection and the two sides fight over the id. Leave `client-id`
empty and the MQTT 5 broker assigns one (`AssignedClientID` in CONNACK), or give
every instance a distinct id.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.publisher`
  becomes an independently configured bean; inject by name to reach different
  brokers.
* **Custom driver**: provide a bean implementing `StarterMQTTProducer.Driver`
  to take over producer connection assembly (`common.Dial` is the shared
  helper). The bundled `DefaultDriver` is registered unconditionally; an entry
  picks it or a company bean by name via its `driver` key (empty = the single
  `Driver` bean; once the application registers its own, an empty key is an
  error — name the bean in `driver`).
* **Chain customization**: `(*Publisher).SetPublishWrapper` installs a layer
  over the publish chain at build time.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Publisher).Ping`) unless `health=false`.

The raw `autopaho.ConnectionManager` is package-private: the Publisher is the
only entry, so there is no ungoverned publish path.
