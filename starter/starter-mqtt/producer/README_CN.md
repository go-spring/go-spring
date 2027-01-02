# starter-mqtt producer

[English](README.md) | [中文](README_CN.md)

MQTT 5 驱动的出站半边：每个 `spring.messaging.publisher.<name>` 条目对应一个
`messaging.Publisher` bean，各自持有独立的
[paho.golang/autopaho](https://github.com/eclipse/paho.golang) 连接。入站半边是
独立的 [mqtt-consumer](../consumer) starter；两者只共享 [common](../common) 里的
连接配置与消息约定。

## 安装

```bash
go get go-spring.org/starter-mqtt
```

## 快速开始

### 1. 导入 producer starter

```go
import _ "go-spring.org/starter-mqtt/producer"
```

consumer starter 是独立的：只发布的应用不会链接 consumer。

### 2. 配置

```properties
spring.messaging.publisher.main.backend=mqtt
spring.messaging.publisher.main.broker=tcp://127.0.0.1:1883
```

### 3. 发布

按实例名注入 bean，topic 在每次调用时指定：

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "sensors/temp", &messaging.Message{Payload: []byte("21.5")})
}
```

每次发布以 QoS 1 发送，声明自己的 operation，经治理链（observe → 限流/熔断 →
fault）执行，并产出 `messaging.*` span、指标与 access 日志。

## Client ID 冲突

MQTT broker 同一 client id 只允许一条活跃会话。若同一进程内的 producer 与
consumer（或两个副本）使用相同的 `client-id`，broker 会驱逐其中一条连接，双方
反复抢占该 id。留空则由 MQTT 5 broker 分配一个 id（CONNACK 返回
`AssignedClientID`），或为每个实例分配不同的 id。

## 进阶能力

* **多实例**：`spring.messaging.publisher` 下的每个条目都是独立配置的 bean；
  按名称注入可访问不同 broker。
* **自定义 Driver**：提供实现 `StarterMQTTProducer.Driver` 的 bean 即可接管
  producer 连接组装（`common.Dial` 是共享助手）。内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名选它或公司
  bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了 `Driver` 后留空
  即报错，须在 `driver` 里写明用哪个）。
* **链定制**：`(*Publisher).SetPublishWrapper` 在构建期给发布链套一层。
* **健康检查**：除非 `health=false`，每个实例注册一个就绪/启动探针（probe =
  `(*Publisher).Ping`）。

原始 `autopaho.ConnectionManager` 是包私有的：Publisher 是唯一入口，不存在
绕过治理的发布路径。
