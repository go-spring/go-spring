# starter-nats

[English](README.md) | [中文](README_CN.md)

`starter-nats` 把 [NATS](https://nats.io/) 接入 Go-Spring：每个出站实例一个
broker 中立的 `messaging.Publisher` bean，每个入站实例一个消费者 `gs.Server`。

## 安装

```bash
go get go-spring.org/starter-nats
```

```go
import _ "go-spring.org/starter-nats"
```

## 配置

每个方向各自一条实例——它们从不共用 bean。

```properties
spring.messaging.publisher.main.backend=nats
spring.messaging.publisher.main.url=nats://127.0.0.1:4222

spring.messaging.consumer.worker.backend=nats
spring.messaging.consumer.worker.url=nats://127.0.0.1:4222
spring.messaging.consumer.worker.topics=demo.pubsub,demo.queue
spring.messaging.consumer.worker.group=workers
```

- `group` 是套到所有 topic 上的 NATS queue group，**必填**。普通广播订阅不在建模范围内。
- 两条 `topics` 和 `group` 相同的 consumer entry 构成竞争消费者，投递按组内分摊。
- 连接键：`url`、`name`、`username`/`password`/`token`、`creds-file`、
  `nkey-file`、`tls`、`max-reconnects`、`reconnect-wait`、`connect-timeout`、
  `ping`。publisher 额外接受 `governance.timeout`、`governance.connect-timeout`
  和 `governance.retry.*`。

## 发布

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "demo.pubsub", &messaging.Message{Payload: []byte("hi")})
}
```

## 消费

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    switch topic {
    case "demo.pubsub":
        fmt.Println("pubsub:", string(m.Payload))
    case "demo.queue":
        fmt.Println("queue:", string(m.Payload))
    }
    return nil
}

gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]())
```

## 说明

- 发布/消费都会声明 operation，并跑在连接的治理/可观测层下；trace 上下文与压测标记
  骑在 NATS headers 上。
- 消费者是 `gs.Server`：应用发出就绪信号后建立订阅，停机时排空。
