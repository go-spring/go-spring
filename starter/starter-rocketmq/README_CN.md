# starter-rocketmq

[English](README.md) | [中文](README_CN.md)

`starter-rocketmq` 把 [RocketMQ](https://rocketmq.apache.org/) 接入 Go-Spring：
每个出站实例一个 broker 中立的 `messaging.Publisher` bean，每个入站实例一个消费者
`gs.Server`。每个方向 bean 自己持有它底下的原生 SDK 对象。

## 安装

```bash
go get go-spring.org/starter-rocketmq
```

```go
import _ "go-spring.org/starter-rocketmq"
```

## 配置

每个方向各自一条实例——它们从不共用 bean。

```properties
spring.messaging.publisher.b.backend=rocketmq
spring.messaging.publisher.b.name-servers=127.0.0.1:9876

spring.messaging.consumer.a.backend=rocketmq
spring.messaging.consumer.a.name-servers=127.0.0.1:9876
spring.messaging.consumer.a.group=hello-group
spring.messaging.consumer.a.topics=hello
```

- `group` 是 RocketMQ 消费者组（clustering 模式），必填。
- 连接键：`name-servers`、`instance-name`、`access-key`/`secret-key`（成对设置）、
  `ping`。publisher 额外接受 `timeout`、`connect-timeout` 和 `retry.*`。

## 发布

```go
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Key: "k1", Payload: []byte("value")})
}
```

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

starter 不再提供共享的包装 bean。pull consumer、顺序消费、事务等本抽象未建模的能力，
请自行构造 SDK 对象（`rocketmq.NewProducer` / `rocketmq.NewPushConsumer`），或注入
`StarterRocketMQ.Driver` bean 调用 `CreateProducer` / `CreatePushConsumer`。
这类对象不受本 starter 的治理与可观测包裹。

## 说明

- 每次发布声明 operation，跑在连接的外站执行器下；每次投递走入站 handle
  （observe → admission → handler）。W3C trace 上下文与压测标记骑在消息 user properties 上。
- handler 失败（或治理拒绝）会要求 RocketMQ 稍后重投。
- RocketMQ SDK 自身的日志仍走 SDK 的 logger（默认 stderr，级别由
  `ROCKETMQ_GO_LOG_LEVEL` 决定），不进入 go-spring 的日志管道。
