# starter-nats producer

[English](README.md) | [中文](README_CN.md)

NATS 驱动的出站半边：每个 `spring.messaging.publisher.<name>` 条目对应一个
`messaging.Publisher` bean，持有自己的 [nats.go](https://github.com/nats-io/nats.go)
连接。入站半边是独立的 [nats-consumer](../consumer) starter；两者只共享
[common](../common) 里的连接配置与消息映射。

## 安装

```bash
go get go-spring.org/starter-nats
```

## 快速开始

### 1. 引入 producer starter

```go
import _ "go-spring.org/starter-nats/producer"
```

consumer starter 的引入是独立的：只做发布的应用不会链接消费端代码。

### 2. 配置

```properties
spring.messaging.publisher.main.backend=nats
spring.messaging.publisher.main.url=nats://127.0.0.1:4222
```

### 3. 发布

按实例名注入，subject 每次调用时指定：

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "orders.created", &messaging.Message{Payload: []byte("value")})
}
```

每次 publish 都声明 operation，经过治理链（observe → 限流/熔断 → fault），
并发出 `messaging.*` span、指标与 access log。

## 进阶

* **多实例**：`spring.messaging.publisher` 下每个条目都是独立配置的 bean，
  按名注入即可访问不同服务器。
* **自定义 driver**：提供实现 `StarterNATSProducer.Driver` 的 bean 接管生产者
  连接装配（共享助手是 `common.Dial`）；内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名选它或公司
  bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了 `Driver` 后留空
  即报错，须在 `driver` 里写明用哪个）。
* **链路定制**：`(*Publisher).SetPublishWrapper` 在装配期给发布链加一层。
* **健康检查**：每个实例默认注册 readiness/startup indicator（探针为
  `(*Publisher).Ping`），可用 `health=false` 关闭。

原始连接是包私有的：Publisher 是唯一入口，不存在绕过治理的发布路径。
