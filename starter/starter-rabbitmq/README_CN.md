# starter-rabbitmq

[English](README.md) | [中文](README_CN.md)

`starter-rabbitmq` 把 [RabbitMQ](https://www.rabbitmq.com/) 接入 Go-Spring：每个
出站实例一个 broker 中立的 `messaging.Publisher` bean，每个入站实例一个消费者
`gs.Server`，另带原生 `*amqp.Connection` 逃生舱。

## 安装

```bash
go get go-spring.org/starter-rabbitmq
```

```go
import _ "go-spring.org/starter-rabbitmq"
```

## 配置

每个方向各自一条实例——它们从不共用 bean。

```properties
spring.messaging.publisher.b.backend=rabbitmq
spring.messaging.publisher.b.url=amqp://guest:guest@127.0.0.1:5672/

spring.messaging.consumer.a.backend=rabbitmq
spring.messaging.consumer.a.url=amqp://guest:guest@127.0.0.1:5672/
spring.messaging.consumer.a.topics=hello
```

- 没有 `group`：RabbitMQ 的队列本身就是消费者组；多条 entry 共享同一队列即构成竞争消费者。
- 连接键：`url`、`vhost`、`heartbeat`、`tls`、`ping`。publisher 额外接受
  `timeout`、`connect-timeout` 和 `retry.*`。

## 发布

```go
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Payload: []byte("value")})
}
```

目的地是队列名，经默认 exchange 发送；每个目的地懒开一个 channel。

## 消费

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]())
```

## 逃生舱

原生 `*amqp.Connection` 可通过具体 bean 拿到（`Pub.Conn`），用于 exchange、
自定义路由、QoS、publisher confirm 等本抽象未建模的 AMQP 能力。

## 说明

- 发布/消费都会声明 operation，并跑在连接的治理/可观测层下；trace 上下文与压测标记骑在
  AMQP headers 上。
- handler 失败或治理拒绝会 nack + requeue，由 broker 重投。
