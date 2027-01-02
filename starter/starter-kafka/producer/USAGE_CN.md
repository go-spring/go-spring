# starter-kafka producer — 使用说明

出站 Kafka starter 的详细参考。概览见 [README_CN.md](README_CN.md)；
入站半边见 [../consumer](../consumer)。连接配置、SASL/TLS 与 record 映射
通过 [../common](../common) 与消费者共享。

**激活方式**：引入包并声明至少一个 `spring.messaging.publisher.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.publisher"))`，只有
`backend=kafka` 的条目会被认领，每个条目生成一个 `messaging.Publisher` bean。
每个实例默认还注册一个 readiness/startup health indicator（名为
`kafka-producer:<name>`）；设置 `health=false` 可把它排除在聚合报告之外。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-kafka/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) 触发
        └─ conf.BindByBackend("${spring.messaging.publisher}", "kafka")
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreatePublisherClient：seeds + kotel 连接级指标 hooks + SASL/TLS + RequiredAcks(AllISR)
  3. ping=true 时执行 common.Probe；失败会关闭 client 并让启动失败
  4. 在原始 client 上构建治理链，再在其上构建 publish 链（EnsureID + 压测标记）

Close（gs destroy）
  Flush（10s 预算）→ Close。Flush 失败会记 ERROR（缓冲消息可能丢失）并向
  destroy hook 返回错误。Close 幂等：重复调用直接返回首次结果，不再操作 client。
```

## 2. 发布路径

`Publish(ctx, topic, msg)`：

1. 信封转换为 `kgo.Record`：topic 每次调用指定，`Value` = payload，headers
   映射，`Key` 仅在非空时设置。消息时间戳不映射——由 broker 打戳。
2. produce 链用配置的 OTel propagator 把本次尝试的 trace context 注入 record
   headers（因此每次重试带自己的 producer span）；traffic propagator 写入压测
   标记（未接相应组件时为 no-op）。
3. record 依次经过 publish 链、治理链（observe → 限流/熔断 → fault）和原始
   client 的同步 `ProduceSync`；broker 的 ack 或错误返回给调用方。

`ProduceSync(ctx, recs...)` 是原始 record 入口：仍走治理链，但跳过信封准备层。
空批次不声明 topic；批次内记录 topic 不一致时也不声明 topic——只有全部记录
共享同一 topic 时才归属到该 topic。

默认值是有意为之：

- `RequiredAcks=AllISRAcks`，保留 franz-go 的幂等 producer；batch/压缩用
  franz-go 默认值。
- 重试默认为零（恰好一次）：produce 非幂等，重试就是第二条消息。治理 `retry.*` 同样不会重发，
  除非实例设 `retry-writes=true`（只对调用方保证幂等的发布开启），并自己承担重复的后果。

## 3. 配置项

所有 key 位于 `spring.messaging.publisher.<name>.` 下。

### 3.1 连接与探针

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须是 `kafka`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.kafka.producer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.kafka.producer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.publisher` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `brokers` | string | — | **必填**；seed broker CSV，如 `host1:9092,host2:9092`。client 会自行学习完整集群。 |
| `ping` | bool | false | 启动探针：driver 返回 client 后执行一次 `Ping`（受 `ping-timeout` 约束）。broker 不可达时在启动期失败。 |
| `ping-timeout` | duration | `1500ms` | 单次启动探针预算（拨号、TLS 握手、认证、一次轻量请求）。 |
| `health` | bool | true | 注册 readiness/startup indicator（`kafka-producer:<name>`，探针为 `(*Publisher).Ping`）。`false` 表示该实例不进入聚合报告。 |

### 3.2 SASL

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `sasl.enabled` | bool | false | 开启 SASL。 |
| `sasl.mechanism` | string | `plain` | `plain`、`scram-sha-256`、`scram-sha-512`（大小写不敏感）。 |
| `sasl.username` / `sasl.password` | string | "" | 开启 SASL 时必填。 |

### 3.3 TLS

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `tls.enabled` | bool | false | 开启传输加密。 |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS 客户端证书对。 |
| `tls.ca-file` | string | "" | 校验 broker 的 CA。 |
| `tls.server-name` | string | "" | SNI / 校验名。 |
| `tls.insecure-skip-verify` | bool | false | 跳过校验（禁止用于生产）。 |

### 3.4 生产策略基线

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `timeout` | duration | 未设置 | 无推送规则时，同步 produce 的静态调用超时。 |
| `retry.*` | block | 无 | 静态重试计划；缺省 = 恰好一次。只有 `retry-writes=true` 时才对发布生效。 |
| `retry-writes` | bool | false | 解除发布的不重试保护：只有设为 true，治理 `retry.*` 才会重发；未设时重试规则不会重发；设置后重复发送由配置者负责。 |

推送的治理文档可按服务标签覆盖该基线。

## 4. 治理与可观测

- 服务标签为 `kafka:<brokers>`——就是 `brokers` 字符串，是出站治理规则匹配用的
  label；每个 publisher 实例拥有自己的治理链与熔断状态。
- 每次 produce 声明 operation（`messaging.system=kafka`、
  `messaging.operation=send`，topic 作为 detail），由 executor 发出 span、
  时延指标、调用计数与 access log。
- access log tag 为 `kafka.access`；级别随结果变化（失败 Warn、带 topic 成功
  Debug、无 topic 成功 Info）。
- kotel meter 只发连接级指标（broker 连接/断开与线上读写字节）；其 tracer 与
  每 record 计数器已关闭，trace 与每调用指标只来自框架的 produce operation。

## 5. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `failed to ping kafka` | broker 不可达、SASL/TLS 不匹配 | 修正连通性或凭据；探针只在 `ping=true` 时运行。 |
| 启动失败 `unsupported kafka sasl mechanism` | 枚举拼错 | 使用 `plain`、`scram-sha-256` 或 `scram-sha-512`。 |
| produce 被重试/重复 | 声明了 `retry.*` 且 `retry-writes=true` | produce 非幂等，保持 `retry-writes=false` 或删除重试计划。 |
| 有治理规则但没限流 | 直接调用原始 client | 原始 `*kgo.Client` 是包私有的；只有 Publisher 的 `Publish`/`ProduceSync` 受治理。 |
| 没有 trace/指标 | 未引入 `starter-otel` | executor 与 kotel 连接级指标依赖 OTel 全局设施。 |

## 6. 设计说明

- 每个实例默认注册 health indicator（`health=true`）：名称为
  `kafka-producer:<name>`，探针为 `(*Publisher).Ping`，属于 readiness + startup
  组（绝不含 liveness——broker 故障不应导致 pod 重启）。
- 原始 client 包私有：Publisher 是唯一入口，不存在绕过治理的 produce 路径。
- 自定义 `Driver` 只替换生产者 client 装配；治理仍在上一层，即 Publisher bean。
