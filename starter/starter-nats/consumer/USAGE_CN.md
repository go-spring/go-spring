# starter-nats consumer — 使用说明

入站 NATS starter 的详细参考。概览见 [README_CN.md](README_CN.md)；
出站半边见 [../producer](../producer)。连接配置、TLS 与消息映射通过
[../common](../common) 与生产者共享。

**激活方式**：引入包并声明至少一个 `spring.messaging.consumer.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.consumer"))`，只有
`backend=nats` 的条目会被认领，每个条目生成一个 `gs.Server`。每个实例默认还
注册一个 readiness/startup health indicator（名为 `nats-consumer:<name>`）；
`health=false` 可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-nats/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) 触发
        └─ conf.BindByBackend("${spring.messaging.consumer}", "nats")
              └─ Provide(newConsumer, IndexArg name/config/driver/middleware)
                   .Name(name).As[gs.Server]()

newConsumer
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateConsumerConn：重连/超时回调、认证、TLS、nats.Connect
  3. ping=true 时执行 common.CheckStartupConnectivity；失败会 drain 连接并让启动失败
  4. 构建 inbound handle（observe → admission → handler）；用 recover 与可选
     middleware 包装应用唯一的 handler

Run —— 就绪信号后按 group QueueSubscribe 每个 topic，然后阻塞到 ctx 取消或 Stop
       被调用。Run 只负责启动与阻塞；once 保护的清理归 Stop：取消等待、退订所有 topic 并
       drain 连接；因此 Stop 可重入并返回 drain 的错误。
```

## 2. 投递语义

每条消息在 nats.go 回调上同步处理：

1. 从消息 headers 提取 trace context；traffic propagator 恢复压测标记。
2. 投递经过 inbound handle：observe → admission（限流/隔离/放火）→ handler。
3. 核心 NATS **没有应用级 nack**。治理拒绝记 Warn 并丢弃消息；handler 报错
   记 Error 且不重投。重试兜底（或死信）是 handler 的职责。

消息映射保留 Key、Payload、Headers；排序 key 走保留的 `x-msg-key` header，
消费时还原到 `Message.Key`。消息来源 subject 作为 topic 传给 handler。

所有配置的 topic 都在必填的 `group`（queue group，竞争消费）下订阅；不支持
广播订阅。

## 3. 配置项

所有 key 位于 `spring.messaging.consumer.<name>.` 下。

### 3.1 连接与探针

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须是 `nats`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.nats.consumer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.nats.consumer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.consumer` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `url` | string | — | **必填**；服务器 URL，多地址用逗号分隔。 |
| `name` | string | "" | 上报给服务器的连接名。 |
| `username` / `password` / `token` | string | "" | 认证方式，三选一。 |
| `creds-file` / `nkey-file` | string | "" | NATS 2.x 凭据 / nkey seed。 |
| `max-reconnects` | int | 60 | `-1` 表示无限。 |
| `reconnect-wait` | duration | `2s` | 重连间隔。 |
| `connect-timeout` | duration | `5s` | 初次拨号预算。 |
| `ping` | bool | false | 启动连通性检查：driver 返回后执行一次有界的 flush 往返；失败会 drain 连接并让启动失败。 |
| `ping-timeout` | duration | `1500ms` | 单次启动往返预算。 |
| `health` | bool | true | 注册 readiness/startup indicator（`nats-consumer:<name>`，探针为 `(*Consumer).Ping`）。 |

### 3.2 TLS

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `tls.enabled` | bool | false | 开启传输加密。 |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS 客户端证书对。 |
| `tls.ca-file` | string | "" | 校验服务器的 CA。 |
| `tls.server-name` | string | "" | SNI / 校验名。 |
| `tls.insecure-skip-verify` | bool | false | 跳过校验（禁止用于生产）。 |

### 3.3 消费者身份

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `group` | string | — | **必填**；应用到所有 subject 的 queue group（竞争消费）。 |
| `topics` | list | — | **必填**（至少一个）；每个 subject 都在该 group 下订阅，handler 收到来源 subject。 |

## 4. 治理与可观测

- 服务标签为 `nats:<url>`——就是 `url` 字符串。同一服务器列表上的所有 consumer
  实例共享限流/熔断状态。
- 每次投递声明 operation（`messaging.system=nats`、
  `messaging.operation=process`，subject 作为 detail），由 inbound handle 发出
  span、时延指标、活跃请求 gauge 与 access log。
- access log tag 为 `nats.access`。
- 自定义 Driver 可设置 `DefaultDriver.Observe` 替换方向级 OTel observer；
  否则 starter 为 `go-spring.org/starter-nats/consumer` 作用域创建一个。

## 5. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `startup connectivity check failed` | 服务器不可达或认证/TLS 错误 | 修正连通性或凭据；检查只在 `ping=true` 时运行。 |
| 消息被治理 Warn 丢弃 | admission 拒绝了投递 | 核心 NATS 无法 nack；调整限额或接受丢弃。 |
| handler 失败后不重投 | 核心 NATS 没有 nack | 在 handler 内实现重试/死信。 |
| 没有 trace/指标 | 未引入 `starter-otel` | inbound handle 与连接状态计数器依赖 OTel 全局设施。 |

## 6. 设计说明

- 每个实例默认注册 health indicator（`health=true`）：名称为
  `nats-consumer:<name>`，探针为 `(*Consumer).Ping`（一次 flush 往返），
  经 collector 默认进入 readiness + startup（不含 liveness）。
- 原始连接包私有：Consumer 是唯一入口。
- 自定义 `Driver` 只替换消费者连接装配；治理仍在上一层，即 Consumer bean。
