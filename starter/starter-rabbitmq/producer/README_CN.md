# starter-rabbitmq producer

[English](README.md) | [中文](README_CN.md)

RabbitMQ 驱动的出站半边：每个 `spring.messaging.publisher.<name>` 条目对应
一个 `messaging.Publisher` bean，各自持有独立的
[amqp091-go](https://github.com/rabbitmq/amqp091-go) 连接。入站半边是独立的
[rabbitmq-consumer](../consumer) starter；两者只共享 [common](../common) 中的
连接配置与消息标识。

## 安装

```bash
go get go-spring.org/starter-rabbitmq
```

## 快速开始

### 1. 引入 producer starter

```go
import _ "go-spring.org/starter-rabbitmq/producer"
```

consumer starter 是独立的：只发布的应用不会链接 consumer。

### 2. 配置

```properties
spring.messaging.publisher.main.backend=rabbitmq
spring.messaging.publisher.main.url=amqp://guest:guest@127.0.0.1:5672/
```

### 3. 发布

按实例名注入 bean，每次调用指定目标队列：

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Payload: []byte("value")})
}
```

topic 即队列名，经默认交换机发送；每个 topic 懒加载一个 channel，开 channel 这一步
在受治理的调用内部。每次发布都会声明操作，走治理链（可观测 → 限流/熔断 → 放火），
并产出 `messaging.*` span、指标与访问日志，channel 打不开也算一次。

## 高级特性

* **多实例**：`spring.messaging.publisher` 下的每个条目都是独立配置的 bean，
  按名注入即可访问不同 broker 或虚拟主机。
* **自定义驱动**：提供实现 `StarterRabbitMQProducer.Driver` 的 bean 即可接管
  producer 连接装配（`common.Dial` 是共享辅助函数）。内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名选它或公司
  bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了 `Driver` 后留空
  即报错，须在 `driver` 里写明用哪个）。
* **链定制**：`(*Publisher).SetPublishWrapper` 在构建期给发布链加一层。
* **健康检查**：除非 `health=false`，每个实例注册一个就绪/启动探针
  （探针 = `(*Publisher).Ping`）。
* **断线恢复**：后台监视连接关闭；连接断开后丢弃缓存 channel，并经 Driver 重拨（固定间隔 1s 重试，直到成功或 `Close`），恢复后后续 `Publish` 照常成功。中断期间的发布返回错误（发布仍保持只跑一次，不会静默重发）。
* **原始逃生口**：`(*Publisher).Conn()` 返回当前的原始 `*amqp.Connection`，可用于交换机、
  自定义路由和 publisher confirm；经它发布将绕过治理链。重连后会换成新连接，不要跨重连长期持有旧值。
