# starter-rocketmq consumer

[English](README.md) | [中文](README_CN.md)

RocketMQ 驱动的入站半边：每个 `spring.messaging.consumer.<name>` 条目对应一个
`gs.Server`，持有自己的
[rocketmq-client-go](https://github.com/apache/rocketmq-client-go) push
consumer。出站半边是独立的 [rocketmq-producer](../producer) starter；两者只共享
[common](../common) 里的连接配置与身份值。

## 安装

```bash
go get go-spring.org/starter-rocketmq
```

## 快速开始

### 1. 引入 consumer starter

```go
import _ "go-spring.org/starter-rocketmq/consumer"
```

producer starter 的引入是独立的：只做消费的应用不会链接生产端代码。

### 2. 配置

```properties
spring.messaging.consumer.a.backend=rocketmq
spring.messaging.consumer.a.name-servers=127.0.0.1:9876
spring.messaging.consumer.a.group=orders-workers
spring.messaging.consumer.a.topics=orders,orders-retry
```

### 3. 消费

提供一个 `messaging.Handler` bean；每个消费者实例按类型注入它，并以消息来源的
topic 调用。消费者持有 push consumer：应用就绪后订阅每个 topic 并启动，
`Stop` 时关闭。

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

handler 报错（或治理拒绝）返回 `ConsumeRetryLater`，RocketMQ 会重投；成功则
ack。毒消息的兜底（重试/死信）是 handler 的职责。

## 进阶

* **多实例**：`spring.messaging.consumer` 下每个条目都是独立配置的 bean，
  各有自己的 group 与 topics。
* **自定义 driver**：提供实现 `StarterRocketMQConsumer.Driver` 的 bean 接管
  消费者装配（共享基座是 `DefaultDriver.DialPushConsumer`）；内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名选它或公司
  bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了 `Driver` 后留空
  即报错，须在 `driver` 里写明用哪个）。
* **中间件**：可选的 `messaging.Middleware` bean 会包在 handler 外层。
* **健康检查**：每个实例默认注册 readiness/startup indicator（探针为
  `(*Consumer).Ping`），可用 `health=false` 关闭。
* **逃生通道**：注入 `Driver` bean 调用 `CreatePushConsumer`，使用本抽象未建模
  的 SDK 能力（拉取消费、顺序消费、tag 表达式等）；这类 consumer 不受 starter
  治理。

原始 push consumer 是包私有的：Consumer 是唯一受治理入口。RocketMQ SDK 日志
留在 SDK 自己的 logger（stderr；用 `ROCKETMQ_GO_LOG_LEVEL` 调级），不进
go-spring 日志管线。
