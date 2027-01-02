# starter-pulsar consumer

[English](README.md) | [中文](README_CN.md)

Pulsar 驱动的入站半边：每个 `spring.messaging.consumer.<name>` 条目对应一个
`gs.Server`，持有自己的
[pulsar-client-go](https://github.com/apache/pulsar-client-go) client。出站半边是
独立的 [pulsar-producer](../producer) starter；两者只共享
[common](../common) 里的连接配置与消息映射。

## 安装

```bash
go get go-spring.org/starter-pulsar
```

## 快速开始

### 1. 引入 consumer starter

```go
import _ "go-spring.org/starter-pulsar/consumer"
```

producer starter 的引入是独立的：只做消费的应用不会链接生产端代码。

### 2. 配置

```properties
spring.messaging.consumer.a.backend=pulsar
spring.messaging.consumer.a.url=pulsar://127.0.0.1:6650
spring.messaging.consumer.a.group=orders-workers
spring.messaging.consumer.a.topics=persistent://public/default/orders,persistent://public/default/payments
```

### 3. 消费

提供一个 `messaging.Handler` bean；每个消费者实例按类型注入它，并以消息来源的
topic 调用。消费者持有订阅，在应用就绪后启动，关闭时停止。

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

每个配置的 topic 都在必填的 `group` 下以 shared subscription（竞争消费）订阅。
处理成功 ack；治理拒绝或 handler 报错会 nack，Pulsar 会重新投递（SDK 默认约
1 分钟后重投；starter 未暴露订阅的重投或死信策略）。

## 进阶

* **多实例**：`spring.messaging.consumer` 下每个条目都是独立配置的 bean，
  各有自己的 group 与 topics。
* **自定义 driver**：提供实现 `StarterPulsarConsumer.Driver` 的 bean 接管消费者
  client 装配（共享助手是 `common.Dial`）；内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名选它或公司
  bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了 `Driver` 后留空
  即报错，须在 `driver` 里写明用哪个）。
* **中间件**：可选的 `messaging.Middleware` bean 会包在 handler 外层。
* **健康检查**：每个实例默认注册 readiness/startup indicator（探针为
  `(*Consumer).Ping`，一次 topic 元数据往返），可用 `health=false` 关闭。

client 是包私有的：Consumer 是唯一入口。
