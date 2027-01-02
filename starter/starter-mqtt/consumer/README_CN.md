# starter-mqtt consumer

[English](README.md) | [中文](README_CN.md)

MQTT 5 驱动的入站半边：每个 `spring.messaging.consumer.<name>` 条目对应一个
`gs.Server`，各自持有独立的
[paho.golang/autopaho](https://github.com/eclipse/paho.golang) 连接。出站半边是
独立的 [mqtt-producer](../producer) starter；两者只共享 [common](../common) 里的
连接配置与消息约定。

## 安装

```bash
go get go-spring.org/starter-mqtt
```

## 快速开始

### 1. 导入 consumer starter

```go
import _ "go-spring.org/starter-mqtt/consumer"
```

producer starter 是独立的：只消费的应用不会链接 producer。

### 2. 配置

```properties
spring.messaging.consumer.a.backend=mqtt
spring.messaging.consumer.a.broker=tcp://127.0.0.1:1883
spring.messaging.consumer.a.topics=sensors/temp,sensors/humidity
# 可选：共享订阅 "$share/workers/<topic>"
spring.messaging.consumer.a.group=workers
```

### 3. 消费

提供一个 `messaging.Handler` bean；每个 consumer 实例按类型注入它，并以消息
来源的 topic 调用。consumer 自己管理订阅，在应用就绪后启动，每次重连后恢复
订阅，关闭时断开连接。

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

非空 `group` 会把每个 topic 变成 MQTT 5 共享订阅
（`$share/<group>/<topic>`），同一服务的副本因此分摊负载；为空则是普通订阅。
group 不能包含 `/`。

MQTT 没有应用级 nack：治理拒绝会记日志并丢弃消息；handler 错误会记日志且不会
重投。

## Client ID 冲突

MQTT broker 同一 client id 只允许一条活跃会话。若同一进程内的 producer 与
consumer（或两个副本）使用相同的 `client-id`，broker 会驱逐其中一条连接，双方
反复抢占该 id。留空则由 MQTT 5 broker 分配一个 id（CONNACK 返回
`AssignedClientID`），或为每个实例分配不同的 id。

## 进阶能力

* **多实例**：`spring.messaging.consumer` 下的每个条目都是独立配置的 bean，
  各自拥有 group 与 topics。
* **自定义 Driver**：提供实现 `StarterMQTTConsumer.Driver` 的 bean 即可接管
  consumer 连接组装（`common.Dial` 是共享助手）。内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名选它或公司
  bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了 `Driver` 后留空
  即报错，须在 `driver` 里写明用哪个）。
* **中间件**：可选的 `messaging.Middleware` bean 会包裹 handler。
* **健康检查**：除非 `health=false`，每个实例注册一个就绪/启动探针（probe =
  `(*Consumer).Ping`）。

原始连接管理器是包私有的：Consumer 是唯一入口。
