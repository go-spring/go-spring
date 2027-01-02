# starter-kafka consumer — 使用说明

入站 Kafka starter 的详细参考。概览见 [README_CN.md](README_CN.md)；
出站半边见 [../producer](../producer)。连接配置、SASL/TLS 与 record 映射
通过 [../common](../common) 与生产者共享。

**激活方式**：引入包并声明至少一个 `spring.messaging.consumer.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.consumer"))`，只有
`backend=kafka` 的条目会被认领，每个条目生成一个 `gs.Server`。
每个实例默认注册一个 readiness/startup health indicator（名为
`kafka-consumer:<name>`，探针为 `(*Consumer).Ping`）；设置 `health=false`
可把它排除在聚合报告之外。原始 client 仍包私有，但集群探测是公开的：
只做消费的应用不需要为探针引入 producer。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-kafka/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) 触发
        └─ conf.BindByBackend("${spring.messaging.consumer}", "kafka")
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

NewConsumer
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateConsumerClient：seeds + kotel 连接级指标 hooks + SASL/TLS + consumer group、
     topics 与 AutoCommitMarks——group/topics 在构造时固定
  3. ping=true 时执行 common.Probe；失败会关闭 client 并让启动失败
  4. 构建 inbound handle（observe → admission → handler）；用 recover 与可选
     middleware 包装应用唯一的 handler

Run —— 等待就绪信号后开始 poll，直到 ctx 取消或 Stop 被调用。Run 只负责启动与阻塞；once 保护的清理归 Stop：停止 poll 循环并关闭 client；因此 Stop 可重入。client 没有
       关闭错误，Stop 返回 nil。
```

## 2. 投递语义

每条 poll 到的 record 在 poll 循环上同步处理：

1. 配置的 OTel propagator 从 record headers 提取 trace context；traffic
   propagator 恢复压测标记。
2. 投递经过 inbound handle：observe → admission（限流/隔离/放火）→ handler。
3. 成功后 record 被**标记**提交（`AutoCommitMarks`）。只有被标记的 record
   才推进 offset，且只沿连续成功前缀前进：同一分区一旦有 record 失败，它之后
   的 record 即使处理成功也不再标记，提交位点停在第一个失败处。
4. 治理拒绝会原地重试同一条 record，等待时间限制在 500ms 到 5s 之间；
   不会提交。
5. handler 报错时该 record 不被标记，同分区之后已处理的 record 也不再标记，
   两者会在下次 rebalance/重启时一并重投（at-least-once，可能重复）。毒消息
   的兜底（重试/死信）是 handler 的职责——静默丢弃会让同一个 handler 在此处
   与其他 broker 上行为不一致。

record 映射保留 Key、Payload、Headers 与 broker 打戳的时间戳。与配置的
propagator 的 trace key 或压测标记冲突的 header 会在提取时被覆盖。

group 与 topics 在 client 构造时固定，因此一个 consumer bean 就是一个 group：
一个逻辑消费者用一个条目。

## 3. 配置项

所有 key 位于 `spring.messaging.consumer.<name>.` 下。

### 3.1 连接与探针

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须是 `kafka`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.kafka.consumer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.kafka.consumer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.consumer` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `brokers` | string | — | **必填**；seed broker CSV。 |
| `ping` | bool | false | 启动探针：driver 返回 client 后执行一次 `Ping`（受 `ping-timeout` 约束）。 |
| `ping-timeout` | duration | `1500ms` | 单次启动探针预算。 |
| `health` | bool | true | 注册 readiness/startup indicator（`kafka-consumer:<name>`，探针为 `(*Consumer).Ping`）。`false` 表示该实例不进入聚合报告。 |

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

### 3.4 消费者身份

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `group` | string | — | **必填**；consumer group id，构造时固定。 |
| `topics` | list | — | **必填**（至少一个）；所有 topic 的 record 都投递给唯一 handler，并带上来源 topic。 |

## 4. 治理与可观测

- 服务标签为 `kafka:<brokers>`——就是 `brokers` 字符串，是入站治理规则匹配用的
  label。入站准入包含限流、bulkhead 与故障注入；熔断只在出站侧。
- 每条投递声明 operation（`messaging.system=kafka`、
  `messaging.operation=process`，topic 作为 detail），由 inbound handle 发出
  span、时延指标、活跃请求 gauge 与 access log。
- access log tag 为 `kafka.access`。
- kotel meter 只发连接级指标（broker 连接/断开与线上读写字节）；其 tracer 与
  每 record 计数器已关闭，每条 record 只发一条框架 span。

## 5. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `failed to ping kafka` | broker 不可达、SASL/TLS 不匹配 | 修正连通性或凭据；探针只在 `ping=true` 时运行。 |
| 启动失败 `unsupported kafka sasl mechanism` | 枚举拼错 | 使用 `plain`、`scram-sha-256` 或 `scram-sha-512`。 |
| 同一条 record 无限重投 | handler 一直失败 | 在 handler 里限定重试（`messaging.Retry` / `messaging.DeadLetter`）。 |
| offset 一直不推进 | handler 返回了错误 | 只有成功处理才会标记提交。 |
| 没有 trace/指标 | 未引入 `starter-otel` | inbound handle 与 kotel 连接级指标依赖 OTel 全局设施。 |

## 6. 设计说明

- 每个实例默认注册 health indicator（`health=true`）：名称为
  `kafka-consumer:<name>`，探针为 `(*Consumer).Ping`，属于 readiness + startup
  组（绝不含 liveness——broker 故障不应导致 pod 重启）。探针是集群可达性检查，
  不是投递信号。
- 原始 client 包私有：Consumer 是唯一入口，不存在绕过治理的 poll/commit 路径。
- 自定义 `Driver` 只替换消费者 client 装配；治理仍在上一层，即 Consumer bean。
