# starter-pulsar producer

[English](README.md) | [中文](README_CN.md)

Pulsar 驱动的出站半边：每个 `spring.messaging.publisher.<name>` 条目对应一个
`messaging.Publisher` bean，持有自己的
[pulsar-client-go](https://github.com/apache/pulsar-client-go) client。入站半边是
独立的 [pulsar-consumer](../consumer) starter；两者只共享
[common](../common) 里的连接配置与消息映射。

## 安装

```bash
go get go-spring.org/starter-pulsar
```

## 快速开始

### 1. 引入 producer starter

```go
import _ "go-spring.org/starter-pulsar/producer"
```

consumer starter 的引入是独立的：只做发布的应用不会链接消费端代码。

### 2. 配置

```properties
spring.messaging.publisher.main.backend=pulsar
spring.messaging.publisher.main.url=pulsar://127.0.0.1:6650
```

### 3. 发布

按实例名注入，topic 每次调用时指定：

```go
type Service struct {
    Pub messaging.Publisher `autowire:"main"`
}

func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "persistent://public/default/orders",
        &messaging.Message{Payload: []byte("value")})
}
```

Pulsar 的 producer 绑定单个 topic，因此 publisher 会按 topic 懒创建并缓存
producer。每次 publish 都声明 operation，经过治理链
（observe → 限流/熔断 → fault），并发出 `messaging.*` span、指标与 access log。

## 进阶

* **多实例**：`spring.messaging.publisher` 下每个条目都是独立配置的 bean，
  按名注入即可访问不同集群。
* **自定义 driver**：提供实现 `StarterPulsarProducer.Driver` 的 bean 接管生产者
  client 装配（共享助手是 `common.Dial`）；内置 `DefaultDriver` 无条件注册；条目通过 `driver` key 按名选它或公司
  bean（留空 = 容器中唯一的 `Driver` bean；应用自己注册了 `Driver` 后留空
  即报错，须在 `driver` 里写明用哪个）。
* **健康检查**：每个实例默认注册 readiness/startup indicator（探针为
  `(*Publisher).Ping`，一次 topic 元数据往返），可用 `health=false` 关闭。

client 与按 topic 缓存的 producer 都是包私有的：Publisher 是唯一入口，
不存在绕过治理的发布路径。
