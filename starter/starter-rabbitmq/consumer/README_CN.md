# starter-rabbitmq consumer

[English](README.md) | [中文](README_CN.md)

RabbitMQ 驱动的入站半边：每个 `spring.messaging.consumer.<name>` 条目对应
一个 `gs.Server`，各自持有独立的
[amqp091-go](https://github.com/rabbitmq/amqp091-go) 连接。出站半边是独立的
[rabbitmq-producer](../producer) starter；两者只共享 [common](../common) 中的
连接配置与消息标识。

## 安装

```bash
go get go-spring.org/starter-rabbitmq
```

## 快速开始

### 1. 引入 consumer starter

```go
import _ "go-spring.org/starter-rabbitmq/consumer"
```

producer starter 是独立的：只消费的应用不会链接 producer。

### 2. 配置

```properties
spring.messaging.consumer.a.backend=rabbitmq
spring.messaging.consumer.a.url=amqp://guest:guest@127.0.0.1:5672/
spring.messaging.consumer.a.topics=orders
```

没有 `group` 键：RabbitMQ 队列本身就是消费组，多个实例消费同一队列即形成竞争
消费者。

### 3. 消费

提供一个 `messaging.Handler` bean；每个 consumer 实例按类型注入它，并把消息
来源队列作为参数传入。consumer 持有 channel 与投递循环，先声明并订阅队列、再发就绪信号，
就绪后才启动投递循环处理消息，关闭时释放。

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, queue string, m *messaging.Message) error {
    fmt.Println(queue, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).As[messaging.Handler]()
```

处理成功则 ack。handler 出错或被治理拒绝则 nack 并 requeue，让 broker 重新投递；
治理拒绝会先等待，因为 RabbitMQ 会把消息重新放回队列头部。

## 高级特性

* **多实例**：`spring.messaging.consumer` 下的每个条目都是独立配置的 bean，
  各自订阅自己的队列。
* **自定义驱动**：提供实现 `StarterRabbitMQConsumer.Driver` 的 bean 即可接管
  consumer 连接装配（`common.Dial` 是共享辅助函数）。内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名选它或公司
  bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了 `Driver` 后留空
  即报错，须在 `driver` 里写明用哪个）。
* **中间件**：可选的 `messaging.Middleware` bean 会包裹 handler。
* **健康检查**：除非 `health=false`，每个实例注册一个就绪/启动探针
  （探针 = `(*Consumer).Ping`）。
* **断线恢复**：连接或某个投递流意外关闭时，`Run` 记录告警并恢复——连接已死则经 Driver 重拨（固定间隔 1s 重试，直到成功或停止），随后重新声明并订阅所有队列、重启投递循环；健康探针在恢复前报 DOWN。
* **原始逃生口**：`(*Consumer).Conn()` 返回当前的原始 `*amqp.Connection`；重连后会换成新连接，不要跨重连长期持有旧值。
