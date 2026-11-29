# starter-pulsar

[English](README.md) | [中文](README_CN.md)

`starter-pulsar` 把 [Apache Pulsar](https://pulsar.apache.org/) 接入 Go-Spring：
每个出站实例一个 broker 中立的 `messaging.Publisher` bean，每个入站实例一个消费者
`gs.Server`。

## 安装

```bash
go get go-spring.org/starter-pulsar
```

```go
import _ "go-spring.org/starter-pulsar"
```

## 配置

每个方向各自一条实例——它们从不共用 bean。

```properties
spring.messaging.publisher.b.backend=pulsar
spring.messaging.publisher.b.url=pulsar://127.0.0.1:6650

spring.messaging.consumer.a.backend=pulsar
spring.messaging.consumer.a.url=pulsar://127.0.0.1:6650
spring.messaging.consumer.a.group=hello-sub
spring.messaging.consumer.a.topics=hello
```

- `group` 是 Pulsar 订阅名（shared 订阅），必填。
- 连接键：`url`、`operation-timeout`、`connection-timeout`、`token`、
  `token-from-file`、`tls-*`、`ping`、`health-check-topic`。publisher 额外接受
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

Pulsar 的 producer 绑定单个 topic，因此每个目的地懒创建一个 producer 并缓存。

## 消费

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]())
```

## 说明

- 发布/消费都会声明 operation，并跑在连接的治理/可观测层下；trace 上下文与压测标记骑在
  消息 properties 上。
- handler 失败或治理拒绝会 nack，由 Pulsar 重投。
