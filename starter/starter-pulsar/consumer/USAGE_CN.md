# starter-pulsar consumer — 使用说明

入站 Pulsar starter 的详细参考。概览见 [README_CN.md](README_CN.md)；
出站半边见 [../producer](../producer)。连接配置、TLS 与消息映射通过
[../common](../common) 与生产者共享。

**激活方式**：引入包并声明至少一个 `spring.messaging.consumer.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.consumer"))`，只有
`backend=pulsar` 的条目会被认领，每个条目生成一个 `gs.Server`。每个实例默认还
注册一个 readiness/startup health indicator（名为 `pulsar-consumer:<name>`）；
`health=false` 可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-pulsar/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) 触发
        └─ conf.BindByBackend("${spring.messaging.consumer}", "pulsar")
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

NewConsumer
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateConsumerClient：ClientOptions（超时、认证、TLS）+ pulsar.NewClient
  3. ping=true 时执行 common.Probe；失败会关闭刚建好的 client 并让启动失败
  4. 构建 inbound handle（observe → admission → handler）；用 recover 与可选
     middleware 包装应用唯一的 handler

Run —— 就绪信号后按 shared subscription 订阅每个 topic，每个 topic 一个接收循环，
       然后阻塞到 ctx 取消或 Stop 被调用。Run 只负责启动与阻塞；once 保护的清理归 Stop：取消循环、等待结束、关闭所有 consumer 与 client；因此 Stop 可重入且返回 nil。
```

## 2. 投递语义

每个接收循环阻塞在 `Consumer.Receive(ctx)`，一次处理一条消息：

1. traffic propagator 恢复压测标记；从消息 properties 提取 W3C trace context。
2. 投递经过 inbound handle：observe → admission（限流/隔离/放火）→ handler。
3. 处理成功 ack。治理拒绝或 handler 报错会 nack；starter 固定创建 shared
   subscription（`pulsar.Shared`），未暴露订阅类型、重投策略或 DeadLetterPolicy
   配置，nack 后按 SDK 默认的 negative-ack 重投间隔（1 分钟）重新投递。需要重试
   上限或死信时在 handler 内处理（如 `messaging.Retry` / `messaging.DeadLetter`），
   或改用原生 client。

消息映射保留 Key、Payload、Headers 与 PublishTime；消息来源 topic 作为 topic
传给 handler。

所有配置的 topic 都在必填的 `group` 下以 shared subscription（竞争消费）订阅；
不支持广播/独占订阅。

## 3. 配置项

所有 key 位于 `spring.messaging.consumer.<name>.` 下。

### 3.1 连接与探针

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须是 `pulsar`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.pulsar.consumer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.pulsar.consumer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.consumer` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `url` | string | — | **必填**；Pulsar 服务 URL，如 `pulsar://127.0.0.1:6650`。 |
| `operation-timeout` | duration | `30s` | 订阅、查询 topic 的超时。 |
| `connection-timeout` | duration | `5s` | TCP 连接预算。 |
| `token` | string | "" | JWT token；`token-from-file=true` 时必须非空，写 token 文件路径。 |
| `token-from-file` | bool | false | 把 `token` 解释为文件路径；`token` 为空时绑定期失败。 |
| `ping` | bool | false | 启动连通性检查：driver 返回后查询 `health-check-topic`；失败会关闭 client 并让启动失败。 |
| `health-check-topic` | string | `persistent://public/default/__health_check` | 启动探针与运行时健康探针使用的 topic。 |
| `health` | bool | true | 注册 readiness/startup indicator（`pulsar-consumer:<name>`，探针为 `(*Consumer).Ping`）。 |

配置绑定时调用 `ConnConfig.Validate()`：`token-from-file=true` 且 `token` 为空，
或 `tls-cert-file`/`tls-key-file` 只设一边，都会在绑定期失败。

### 3.2 TLS

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `tls-trust-certs-file` | string | "" | 受信 CA 证书 PEM 包。 |
| `tls-cert-file` / `tls-key-file` | string | "" | mTLS 客户端证书对，必须成对设置（单边在绑定期失败）；两者都设置时还会作为 TLS 认证 provider。 |
| `tls-allow-insecure` | bool | false | 关闭服务器证书校验（禁止用于生产）。 |
| `tls-validate-hostname` | bool | false | 用证书校验 broker 主机名。 |

### 3.3 消费者身份

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `group` | string | — | **必填**；应用到所有 topic 的 Pulsar 订阅名（shared subscription，竞争消费）。 |
| `topics` | list | — | **必填**（至少一个）；每个 topic 都在该订阅下消费，handler 收到来源 topic。 |

## 4. 治理与可观测

- 服务标签为 `pulsar:<经 RedactURL 脱敏的 url>`。同一 URL 上的所有 consumer
  实例共享限流/熔断状态。
- 每次投递声明 operation（`messaging.system=pulsar`、
  `messaging.operation=process`，topic 作为 detail），由 inbound handle 发出
  span、时延指标、活跃请求 gauge 与 access log。
- access log tag 为 `pulsar.access`。

## 5. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `pulsar broker probe failed` | broker 不可达或认证/TLS 错误 | 修正连通性或凭据；探针只在 `ping=true` 时运行。 |
| 消息反复重投 | handler 持续失败或 admission 持续拒绝 | 修复 handler；调整限额；starter 未暴露订阅的重投/死信策略（Nack 按 SDK 默认约 1 分钟重投），毒消息在 handler 内限制（如 `messaging.Retry` / `messaging.DeadLetter`）。 |
| 应用已启动但收不到消息 | 未等到就绪信号，或 `topics` 不匹配 | 只在就绪信号后运行；检查 topic 名。 |
| 没有 trace/指标 | 未引入 `starter-otel` | inbound handle 依赖 OTel 全局设施。 |

## 6. 设计说明

- 每个实例默认注册 health indicator（`health=true`）：名称为
  `pulsar-consumer:<name>`，探针为 `(*Consumer).Ping`。SDK 没有连接级 ping，
  所以 Ping 对 `health-check-topic` 做一次分区元数据查询（一次 broker 往返），
  由调用方 ctx 限界（无 deadline 时用 1 秒）。经 collector 默认进入
  readiness + startup（不含 liveness）。
- client 是包私有的：Consumer 是唯一入口。
- 自定义 `Driver` 只替换消费者 client 装配；治理仍在上一层，即 Consumer bean。
