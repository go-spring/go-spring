# starter-kafka consumer

[English](README.md) | [中文](README_CN.md)

Kafka 驱动的入站半边：每个 `spring.messaging.consumer.<name>` 条目对应一个
`gs.Server`，基于 [twmb/franz-go](https://github.com/twmb/franz-go)。
出站半边是独立的 [kafka-producer](../producer) starter；两者只共享
[common](../common) 里的连接配置与 record 映射。

## 安装

```bash
go get go-spring.org/starter-kafka
```

## 快速开始

### 1. 引入 consumer starter

```go
import _ "go-spring.org/starter-kafka/consumer"
```

producer starter 的引入是独立的：只做消费的应用不会链接生产端代码。

### 2. 配置

```properties
spring.messaging.consumer.a.backend=kafka
spring.messaging.consumer.a.brokers=127.0.0.1:9092
spring.messaging.consumer.a.group=hello-group
spring.messaging.consumer.a.topics=hello
```

### 3. 消费

提供一个 `messaging.Handler` bean；每个消费者实例按类型注入它，并以 record
来源的 topic 调用。消费者持有 poll 循环，在应用就绪后启动，关闭时停止并关闭
client。

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

只有 handler 成功后 record 才会被提交，且只沿分区的连续成功前缀提交：handler
报错后，该 record 及同分区之后已处理的 record 都不提交，在下次 rebalance/重启
时一并重投（at-least-once，可能重复）。治理拒绝会在原地重试同一条 record。毒消息
的兜底（重试/死信）是 handler 的职责。

franz-go 在构造时固定 group 与 topics，因此**一个逻辑消费者用一个 consumer
条目**。

## 进阶

* **多实例**：`spring.messaging.consumer` 下每个条目都是独立配置的 bean，
  各有自己的 group 与 topics。
* **自定义 driver**：提供实现 `StarterKafkaConsumer.Driver` 的 bean 接管消费者
  client 装配。内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名
  选它或公司 bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了
  `Driver` 后留空即报错，须在 `driver` 里写明用哪个）。
* **中间件**：可选的 `messaging.Middleware` bean 会包在 handler 外层。
* **健康检查**：每个实例默认注册 readiness/startup indicator（探针为
  `(*Consumer).Ping`），可用 `health=false` 关闭。

原始 `*kgo.Client` 是包私有的：Consumer 是唯一入口，不存在绕过治理的
poll/commit 路径。`(*Consumer).Ping` 是公开的集群探针，供应用侧 health
indicator 使用。
