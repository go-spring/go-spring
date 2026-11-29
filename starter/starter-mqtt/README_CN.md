# starter-mqtt

[English](README.md) | [中文](README_CN.md)

`starter-mqtt` 把 MQTT 5（经 `paho.golang/autopaho`）接入 Go-Spring：每个出站实例一个
broker 中立的 `messaging.Publisher` bean，每个入站实例一个消费者 `gs.Server`。

## 安装

```bash
go get go-spring.org/starter-mqtt
```

```go
import _ "go-spring.org/starter-mqtt"
```

## 配置

每个方向各自一条实例——它们从不共用 bean。

```properties
spring.messaging.publisher.a.backend=mqtt
spring.messaging.publisher.a.broker=tcp://127.0.0.1:1883

spring.messaging.consumer.a.backend=mqtt
spring.messaging.consumer.a.broker=tcp://127.0.0.1:1883
spring.messaging.consumer.a.topics=go-spring/hello
```

- `group` 映射为 MQTT 5 共享订阅（`$share/<group>/<topic>`）；为空是普通订阅。
  组名不能包含 `/`。
- 连接键：`broker`、`client-id`、`username`/`password`、`clean-session`、
  `keep-alive`、`connect-timeout`、`tls`。

## 发布

```go
type Service struct {
    Pub messaging.Publisher `autowire:"a"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "go-spring/hello", &messaging.Message{Payload: []byte("value")})
}
```

以 QoS 1 发布。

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

- headers（含 W3C trace 上下文）与 Key 骑在 MQTT 5 user properties 上。
- MQTT 没有应用层 nack：handler 失败记日志而非重投。会话/clean-start 语义遵循连接配置。
