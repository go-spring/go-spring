# starter-kafka producer

[English](README.md) | [中文](README_CN.md)

Kafka 驱动的出站半边：每个 `spring.messaging.publisher.<name>` 条目对应一个
`messaging.Publisher` bean，基于 [twmb/franz-go](https://github.com/twmb/franz-go)。
入站半边是独立的 [kafka-consumer](../consumer) starter；两者只共享
[common](../common) 里的连接配置与 record 映射。

## 安装

```bash
go get go-spring.org/starter-kafka
```

## 快速开始

### 1. 引入 producer starter

```go
import _ "go-spring.org/starter-kafka/producer"
```

consumer starter 的引入是独立的：只做生产的应用不会链接消费端代码。

### 2. 配置

```properties
spring.messaging.publisher.b.backend=kafka
spring.messaging.publisher.b.brokers=127.0.0.1:9092
```

### 3. 发布

按实例名注入，topic 每次调用时指定：

```go
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "hello", &messaging.Message{Payload: []byte("value")})
}
```

每次 produce 都声明 operation，经过治理链（observe → 限流/熔断 → fault），
并发出 `messaging.*` span、指标与 access log。produce 是同步的：broker 的
ack 或错误会返回给调用方。

## 进阶

* **多实例**：`spring.messaging.publisher` 下每个条目都是独立配置的 bean，
  按名注入即可访问不同集群。
* **自定义 driver**：提供实现 `StarterKafkaProducer.Driver` 的 bean 接管生产者
  client 装配。内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名
  选它或公司 bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了
  `Driver` 后留空即报错，须在 `driver` 里写明用哪个）。
* **链路定制**：`(*Publisher).SetPublishWrapper` 在装配期给 produce 链加一层。
* **健康检查**：每个实例默认注册 readiness/startup indicator（探针为
  `(*Publisher).Ping`），可用 `health=false` 关闭。

原始 `*kgo.Client` 是包私有的：Publisher 是唯一入口，不存在绕过治理的
produce 路径。
