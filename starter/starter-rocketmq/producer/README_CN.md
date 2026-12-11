# starter-rocketmq producer

[English](README.md) | [中文](README_CN.md)

RocketMQ 驱动的出站半边：每个 `spring.messaging.publisher.<name>` 条目对应一个
`messaging.Publisher` bean，持有自己的
[rocketmq-client-go](https://github.com/apache/rocketmq-client-go) producer。
入站半边是独立的 [rocketmq-consumer](../consumer) starter；两者只共享
[common](../common) 里的连接配置与身份值。

## 安装

```bash
go get go-spring.org/starter-rocketmq
```

## 快速开始

### 1. 引入 producer starter

```go
import _ "go-spring.org/starter-rocketmq/producer"
```

consumer starter 的引入是独立的：只做发布的应用不会链接消费端代码。

### 2. 配置

```properties
spring.messaging.publisher.main.backend=rocketmq
spring.messaging.publisher.main.name-servers=127.0.0.1:9876
```

### 3. 发布

按实例名注入，topic 每次调用时指定：

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "orders", &messaging.Message{
        Key:     "order-42",
        Payload: []byte(`{"id":42}`),
        Headers: map[string]string{"from": "demo"},
    })
}
```

每次 publish 都声明 operation，经过治理链（observe → 限流/熔断 → fault），
并发出 `messaging.*` span、指标与 access log。W3C trace context 走消息的
user properties。

## 进阶

* **多实例**：`spring.messaging.publisher` 下每个条目都是独立配置的 bean，
  按名注入即可访问不同集群。
* **自定义 driver**：提供实现 `StarterRocketMQProducer.Driver` 的 bean 接管
  生产者装配（共享基座是 `DefaultDriver.DialProducer`）；内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名选它或公司
  bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了 `Driver` 后留空
  即报错，须在 `driver` 里写明用哪个）。
* **链路定制**：`(*Publisher).SetPublishWrapper` 在装配期给发布链加一层。
* **健康检查**：每个实例默认注册 readiness/startup indicator（探针为
  `(*Publisher).Ping`），可用 `health=false` 关闭。
* **逃生通道**：注入 `Driver` bean 调用 `CreateProducer`，使用本抽象未建模的
  SDK 能力（事务、单向发送等）；这类 producer 不受 starter 治理。

原始 producer 是包私有的：Publisher 是唯一受治理入口。RocketMQ SDK 日志留在
SDK 自己的 logger（stderr；用 `ROCKETMQ_GO_LOG_LEVEL` 调级），不进 go-spring
日志管线。
