# messaging

[English](README.md) | [中文](README_CN.md)

`messaging` 是与 broker 无关的发布/订阅抽象。两个方向严格分开建模，且从不共用 bean：

- **出站**实例是一个 `Publisher` bean：向调用时指定的 topic 发送 `Message`。
- **入站**实例是一个 `gs.Server` bean（消费者）：它拥有订阅循环，把每条消息连同来源 `topic` 交给应用唯一的 `Handler`。

换 broker（NATS、Kafka、Pulsar、RabbitMQ、MQTT、RocketMQ、...）只改接线，不改业务代码。

## API

| API | 作用 |
| --- | --- |
| `Message{Key, Payload, Headers, Timestamp}` | broker 无关的信封。`Payload` 是不透明 `[]byte`——编码在上一层做。`Key` 是可选的分区/有序键。`Headers` 承载元数据并兼作 W3C trace 上下文载体（`Header`/`SetHeader` nil 安全）。 |
| `Publisher` | 出站 bean。`Publish(ctx, topic, msg)` 在调用时选择目的地（topic / subject / queue，按 broker 自己的术语）。`Close` 释放生产者资源。 |
| `Handler` | `Handle(ctx, topic, msg) error`——一个实例的所有订阅共用一个 handler；`topic` 标明消息来自哪个订阅，应用自己按它分流。非 nil 返回表示投递失败；如何呈现（nack、重投、日志）是 broker 特定的。 |
| 消费者 | 入站 bean，由各 starter 暴露为 `gs.Server`：订阅配置里的每个 topic 并运行投递循环。生命周期（启动、就绪、优雅排空）归框架，和 HTTP server 一致。 |
| `HandlerFunc` | 把普通函数适配成 `Handler`。 |
| `Middleware` / `Chain` | `func(Handler) Handler`，与 HTTP 中间件（`func(http.Handler) http.Handler`）同形。`Chain(m1, m2)(h)` 最外层在前组合；`Chain()` 是恒等。 |
| `Retry(h, RetryPolicy)` | 进程内按指数退避重试（`MaxRetries`、`InitialInterval`、`Multiplier`、`MaxInterval`）；任一次成功即 ack，耗尽后返回错误交给 broker。零值 = 只跑一次。 |
| `DeadLetter(h, dlq, suffix, RetryPolicy)` | 重试耗尽后把消息发到 `topic+suffix`（如 `"orders"` + `".dlq"`）并 ack 原消息。副本保留原 headers，另加 `x-dlq-error` / `x-dlq-retries` / `x-dlq-key`。DLQ 发送本身失败则返回原错误——丢死信比重投更糟。 |
| `Recover(h)` | 把 panic 的 handler 转成错误，一条坏消息杀不死投递循环。 |
| `Recorder` / `NewRecorder()` | 包内提供给测试的 `Publisher`：按 topic 记录每次发送（`Topics`、`Messages`），不投递任何消息。`Fail(err)` 让后续发送失败，用来演练重试 / 死信路径。它是 publisher 的替身，不是 broker——投递语义在这里没有表示。 |
| `NewMessageID()` / `HeaderMessageID` | 生成 32 位 hex id + 它所属的保留 header。至少一次投递下消费端去重是生产必做；以这个 id 为键。driver 的 publisher 侧经 `EnsureMessageID` 缺失即自动盖章。 |

各 starter（`starter-nats`、`starter-kafka`、`starter-pulsar`、`starter-rabbitmq`、
`starter-mqtt`、`starter-rocketmq`）为每个出站实例暴露一个 `messaging.Publisher` bean，
为每个入站实例暴露一个消费者 server。每个 starter 同时暴露原生 client bean
（`*nats.Conn`、`*kgo.Client`、...）作为逃生舱，承接本抽象刻意不建模的 broker 特性。

## 配置

```yaml
spring.messaging.publisher.<name>:
  backend: <broker>
  # 连接配置 + 生产调参

spring.messaging.consumer.<name>:
  backend: <broker>
  # 连接配置 + group + topics
```

两个方向是独立实例：各自建连接。只发就只声明 publisher，只收就只声明 consumer，
两者都做就声明两条 entry。

## 驱动一致性

抽象只承诺「向一个寻址目标发布/订阅」加信封（payload、headers、key、timestamp）。
下表其余能力是各 driver 自己的解释，只写进文档、不做统一承诺；✗ 表示该 broker
表达不了。`Timestamp` 是尽力而为：零值表示该 broker 不提供。

| 能力 | RocketMQ | RabbitMQ | NATS | Kafka (franz-go) | Pulsar | MQTT |
| --- | --- | --- | --- | --- | --- | --- |
| topic | topic | queue | subject | topic | topic | topic |
| group | consumer group | 忽略——队列本身就是组 | queue group | 固定在 client 配置 | shared subscription | 共享订阅（$share/…） |
| headers（trace 载体） | ✓ | ✓ 仅字符串值 | ✓ | ✓ | ✓ | ✓ user properties |
| Key | ✓ | ✓ 经保留 header 往返 | ✓ 经保留 header 往返 | ✓ | ✓ | ✓ 保留 user property |
| Timestamp | ✓ | ✓ | ✗ | ✓ | ✓ | ✗ |
| handler 出错 | 重投 | nack + requeue | 无 ack（记日志） | 不提交 → 重投 | nack → 重投 | 无 ack（记日志） |
| message-id header | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |

在 broker 有 ack/nack 的地方，handler 出错就意味着「投递失败」：没有 driver 会把
被 handler 拒绝的消息上报成功，也没有 driver 会让已提交位点越过它。

## 用法

### 1. 一个 handler，多个 topic

```yaml
spring.messaging.publisher.orders.brokers=...
spring.messaging.consumer.billing.backend=kafka
spring.messaging.consumer.billing.brokers=...
spring.messaging.consumer.billing.group=billing
spring.messaging.consumer.billing.topics=orders,payments
```

```go
// 每个消费者实例按类型注入的唯一 handler。
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    switch topic {
    case "orders":
        return handleOrder(ctx, m)
    case "payments":
        return handlePayment(ctx, m)
    }
    return nil
}

// 出站 bean，按实例名注入。
func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "orders", &messaging.Message{
        Key:     "order-1",
        Payload: []byte(`{"id":1}`),
    })
}
```

框架刻意不做路由：`topic` 原样透传，怎么分流是应用自己的代码。

### 2. 幂等消费

```go
// driver 的 publisher 缺失 message-id 时会自动盖章；自己拥有 id 时才手设：
msg.SetHeader(messaging.HeaderMessageID, messaging.NewMessageID())
// 消费端——至少一次意味着同一个 id 可能到达两次：
if seen := store.CheckOnce(m.Header(messaging.HeaderMessageID)); seen {
    return nil // 重复投递，ack 后跳过
}
```

### 3. 重试、死信、panic 保护

```go
handler := messaging.DeadLetter(
    messaging.Recover(handle),
    dlqPublisher,
    ".dlq",
    messaging.RetryPolicy{MaxRetries: 2, InitialInterval: 100 * time.Millisecond},
)
```

包装顺序有讲究：`Retry(Recover(h), p)`（或上面 `DeadLetter` 包 `Recover`）只把
panic 转成错误一次，然后像其他失败一样重试。死信目的地按每次投递的
`topic + suffix` 派生。

有原生死信能力的 broker（RabbitMQ DLX、RocketMQ DLQ topic）可以直接配置——两条路
都保留原 payload，只是失败元数据不同。

### 4. 中间件

消费关注点按 HTTP 中间件的方式组合。提供一个 `messaging.Middleware` bean，每个消费者
实例按类型注入它，并在构造时套到唯一 handler 上——且位于 `Recover` 之内，链上任何
panic 仍会转成 handler 错误。多个用 `Chain` 组合：

```go
gs.Provide(func() messaging.Middleware {
    return messaging.Chain(logging, idempotent, metrics)
})
```

顺序是最外层在前：`Chain(a, b)(h)` 中 `a` 先于 `b` 包在 `h` 外面。提供多个
`Middleware` bean 会让容器因歧义失败（组合成一条链就够了）。

## 可观测性

埋点建在**各 broker starter** 里——模板是 `starter-nats/observe.go`。抽象对 starter
的要求在形状上保持 broker 中立，因为信封的 headers 就是 W3C trace 上下文载体：

- **Trace**：每次 `Publish` 一个生产者 span，每次 handler 调用一个消费者 span；
  publish 时把 trace 上下文注入消息 headers，consume 时提取，从而跨服务连成一条 trace。
- **Metrics**：`messaging.operation.total` 与 `messaging.operation.duration`，
  带互斥的 `status` 轴（`ok | error`）、`operation`（`publish | consume`）和
  `messaging.system`（broker 名）；`messaging.operation.active` 跟踪在途操作。
- **Log**：每条消息一行 access 日志（`messaging.access` tag）——出错 Warn、成功 Debug。

driver starter 在建连接时接一次。`kafka` 刻意**不**再包一层：它的埋点是 kgo client 级
hook，再包会重复计数——其 hook 的指标名、属性和日志 tag 已与家族词汇对齐，不要再改回。
handler 的错误原样透传：失败如何呈现（nack、重投）仍是 driver 的契约。没装 OTel
provider 时全部 no-op。

## 刻意不建模的东西

- **不做延迟/定时消息。** broker 支持差异极大；用 `cloud/scheduling` 做与 broker 无关的
  延迟投递。
- **不做 batch API。** `Publish` 一次一条；有切片就循环发。
- **不做 schema registry、不做 typed payload。** `Payload` 不透明；在哪里发布就在哪里编码。
- **不做框架路由。** `topic` 交给唯一 handler，分流是应用自己的代码。
- **不做 Supplier/Function/Consumer 语法糖**——原生 client 逃生舱只有一个 import 之遥。
- Kafka（franz-go）把 topics/group 固定在 client 上：一个 consumer bean = 一个逻辑消费者；
  多个 group 就声明多条 consumer entry。
