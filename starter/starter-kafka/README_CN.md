# starter-kafka

[English](README.md) | [中文](README_CN.md)

`starter-kafka` 基于 github.com/twmb/franz-go 提供了 Kafka 客户端封装,
方便在 Go-Spring 应用中集成和使用 Kafka。

## 安装

```bash
go get go-spring.org/starter-kafka
```

## 快速开始

### 1. 引入 `starter-kafka` 包

参考 [main.go](example/main.go) 文件。

```go
import _ "go-spring.org/starter-kafka"
```

### 2. 配置

每个方向各自一条实例：出站放 `spring.messaging.publisher.<name>`，入站放
`spring.messaging.consumer.<name>`。两个方向从不共用 bean。

```properties
spring.messaging.publisher.b.backend=kafka
spring.messaging.consumer.a.backend=kafka

spring.messaging.publisher.b.brokers=127.0.0.1:9092

spring.messaging.consumer.a.brokers=127.0.0.1:9092
spring.messaging.consumer.a.group=hello-group
spring.messaging.consumer.a.topics=hello
```

### 3. 发布

按实例名注入出站 bean，向调用时指定的目的地发送。它声明每次操作的语义、在治理层下
运行（限流、熔断、放火），并发射 `messaging.*` 指标、span 与访问日志。

```go
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Payload: []byte("value")})
}
```

### 4. 消费

提供一个 `messaging.Handler` bean；每个消费者实例按类型注入它，并在投递时带上来源
 topic。消费者是一个由框架启动、停机时排空的 `gs.Server`。

```go
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    fmt.Println(topic, string(m.Payload))
    return nil
}

gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]())
```

franz-go 在构造 client 时就固定了消费 topics 与消费者组，且一个 client 就是单个
consumer，所以**一个逻辑 consumer 对应一条 consumer entry**。trace context 经 kotel
钩子骑在 record header 上，配合 starter-otel 即可串联 producer 与 consumer 链路。

裸 `*kgo.Client` 是包私有的：messaging 的 Publisher/Consumer 是仅有的入口，不存在未治理
的通道。driver 未建模的 Kafka 能力（事务、admin API、自定义消费语义）不对外暴露。

## 高级特性

* **多实例**：`spring.messaging.publisher|consumer` 下的每一项都会成为独立配置的 bean，
  按名称注入即可访问不同的集群或消费者组。
