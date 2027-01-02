# starter-mqtt consumer

[English](README.md) | [中文](README_CN.md)

The inbound half of the MQTT 5 driver: one `gs.Server` per
`spring.messaging.consumer.<name>` entry, over its own
[paho.golang/autopaho](https://github.com/eclipse/paho.golang) connection. The
outbound half is the separate [mqtt-producer](../producer) starter; the two
share only the connection config and message conventions in [common](../common).

## Installation

```bash
go get go-spring.org/starter-mqtt
```

## Quick Start

### 1. Import the consumer starter

```go
import _ "go-spring.org/starter-mqtt/consumer"
```

The producer starter is independent: an application that only consumes does
not link the producer.

### 2. Configure

```properties
spring.messaging.consumer.a.backend=mqtt
spring.messaging.consumer.a.broker=tcp://127.0.0.1:1883
spring.messaging.consumer.a.topics=sensors/temp,sensors/humidity
# optional: shared subscription "$share/workers/<topic>"
spring.messaging.consumer.a.group=workers
```

### 3. Consume

Provide one `messaging.Handler` bean; every consumer instance injects it by
type and calls it with the topic the message came from. The consumer owns the
subscriptions, starts after the application signals readiness, restores them on
every reconnect and disconnects on shutdown.

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

A non-empty `group` turns every topic into an MQTT 5 shared subscription
(`$share/<group>/<topic>`), so replicas of the same service share the load;
empty is a plain subscription. The group must not contain `/`.

MQTT has no application-level nack: a governance refusal is logged and the
message is dropped; a handler error is logged and not redelivered.

## Client IDs

MQTT brokers allow only one live session per client id. If a producer and a
consumer in one process (or two replicas) share the same `client-id`, the broker
evicts one connection and the two sides fight over the id. Leave `client-id`
empty and the MQTT 5 broker assigns one (`AssignedClientID` in CONNACK), or give
every instance a distinct id.

## Advanced Features

* **Multiple instances**: every entry under `spring.messaging.consumer`
  becomes an independently configured bean with its own group and topics.
* **Custom driver**: provide a bean implementing `StarterMQTTConsumer.Driver`
  to take over consumer connection assembly (`common.Dial` is the shared
  helper). The bundled `DefaultDriver` is registered unconditionally; an entry
  picks it or a company bean by name via its `driver` key (empty = the single
  `Driver` bean; once the application registers its own, an empty key is an
  error — name the bean in `driver`).
* **Middleware**: an optional `messaging.Middleware` bean is applied around the
  handler.
* **Health**: each instance registers a readiness/startup indicator (probe =
  `(*Consumer).Ping`) unless `health=false`.

The raw connection manager is package-private: the Consumer is the only entry.
