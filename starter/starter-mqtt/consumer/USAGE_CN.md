# starter-mqtt consumer — 使用参考

MQTT 入站 starter 的详细参考。总览：[README_CN.md](README_CN.md)。出站侧：
[../producer](../producer)。连接键、TLS 与消息约定通过 [../common](../common)
与 producer 共享。

**激活条件**：导入本包并声明至少一个 `spring.messaging.consumer.<name>`
属性。模块为 `gs.Module(gs.OnProperty("spring.messaging.consumer"))`；只有
`backend` 为 `mqtt` 的条目会被认领。每个条目成为一个 `gs.Server`。每个实例
默认还注册一个就绪/启动健康探针（名 `mqtt-consumer:<name>`）；`health=false`
可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-mqtt/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) 触发
        └─ conf.BindByBackend("${spring.messaging.consumer}", "mqtt")
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

NewConsumer
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateConsumer → common.Dial：broker URL、MQTT 5 选项、连接生命周期
     日志/计数桥；同时装入 consumer 的投递路由与重连恢复回调
  3. 启动探针（可选）：ping=true 时按 ping-timeout 有界等待首次连接，失败即
     断开连接（ping=false 时异步建立，由 Run 的首次订阅等待）
  4. 构建入站 handle（observe → 准入 → handler）；用 recover + 可选中间件包裹
     唯一的应用 handler

Run  —— 应用就绪后按 QoS 1 订阅每个 topic（设置 group 时带共享订阅前缀），
       然后阻塞到 ctx 取消或 Stop 被调用。Run 只负责启动与阻塞；once 保护的清理归 Stop：取消等待、退订每个 topic 并断开连接；因此 Stop 可重入并返回断连错误。
```

启动连通性由 `ping` 控制（默认 false）：开启后构造期等待一次首次 broker
连接，由 `ping-timeout` 界定；否则连接异步建立，Run 中的首次订阅会等待连接
而不是让 server 失败。此时 broker 问题表现为消费者暂时收不到消息。

## 2. 投递语义

每条投递的 publish 都在 autopaho 回调上同步执行：

1. 配置的 OTel propagator 从 MQTT 5 user properties 中提取 trace context，
   traffic propagator 提取压测标记。
2. 重建 envelope：user properties 变成 headers；保留属性 `x-msg-key` 被还原为
   `Message.Key`。`Timestamp` 保持零值 —— MQTT 没有发布时间属性。
3. 投递经入站 handle 执行：observe → 准入（限流 / 隔离 / fault）→ handler。
4. MQTT **没有应用级 nack** —— 传输层 ack 已发出。治理拒绝记 warning 并丢弃
   消息；handler 错误记 error 且不会重投。限制重试（或死信路径）由 handler
   自己负责。

传给 handler 的 topic 是实际投递的 topic（不含 `$share/<group>/` 前缀）：
订阅注册表以投递 topic 为 key，只有 SUBSCRIBE 字符串带前缀。

每次重连后 consumer 会重新订阅所有活跃 topic，因为无持久化的 MQTT 会话在新的
网络连接上会丢失订阅。重新订阅跑在 consumer 自己的协程上，不在连接管理器的回调里：
broker 不回 SUBACK 时只拖住这个协程，最多 10s，不拖 `Stop`。`Stop` 会取消还在等待的
重新订阅，每个 UNSUBSCRIBE 也同样以 10s 为上限。

## 3. 配置键

所有键位于 `spring.messaging.consumer.<name>.` 下。

### 3.1 连接

| 键 | 类型 | 默认值 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须为 `mqtt`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.mqtt.consumer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.mqtt.consumer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.consumer` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `broker` | string | — | **必填**；如 `tcp://host:1883`。URL scheme 选择传输：`tcp`、`mqtt`、`ws`（或无 scheme）为明文；`ssl`、`tls`、`mqtts`、`mqtt+ssl`、`tcps`、`wss` 走 TLS。绑定期校验方案与 TLS 的一致性：未知 scheme、明文 scheme + `tls.enabled=true`、TLS scheme + 自定义 `tls.*` 键但 `tls.enabled=false` 都会报错（见 §3.2）。 |
| `client-id` | string | "" | 呈现给 broker 的 client id；留空则由 MQTT 5 broker 分配一个（CONNACK 返回 `AssignedClientID`）。**每条活跃连接必须唯一。** |
| `username` / `password` | string | "" | broker 认证。 |
| `clean-session` | bool | true | 只在首次连接设置 MQTT 5 Clean Start：true 在首次连接时丢弃已有会话状态；同一管理器之后的重连使用 Clean Start false。 |
| `keep-alive` | duration | `30s` | PING 间隔；按 16 位秒数传输，必须落在 `0`–`65535s`，越界在绑定期报错。 |
| `connect-timeout` | duration | `10s` | 单次 broker 连接超时；`0` 回落到 autopaho 的 10s 默认值（不是不设界）。 |
| `ping` | bool | false | 启动连通性检查：管理器创建后等待一次首次连接，由 `ping-timeout` 界定；失败会断开管理器并让启动失败。 |
| `ping-timeout` | duration | `1500ms` | 单次启动连接等待预算。 |
| `health` | bool | true | 注册就绪/启动探针（`mqtt-consumer:<name>`，probe = `(*Consumer).Ping`）。 |

### 3.2 TLS

TLS 本身由 `broker` 的 URL scheme 决定，`tls.enabled` 只决定是否加载下面这组
自定义 TLS 配置。绑定期（`ConnConfig.Validate`）拒绝矛盾或无法拨号的组合：

- `ssl`、`tls`、`mqtts`、`mqtt+ssl`、`tcps` 或 `wss` scheme + `tls.enabled=true`：
  使用下面这组配置建立 TLS 握手。
- `ssl`、`tls`、`mqtts`、`mqtt+ssl`、`tcps` 或 `wss` scheme + `tls.enabled=false`：
  仍然走 TLS，用 Go 默认 TLS 配置（系统根证书、主机名校验）；下面这些键必须全空，
  配了任一自定义键会在绑定期报错（它们会被忽略）。
- `tcp`、`mqtt`、`ws` 或无 scheme：明文；`tls.enabled` 必须为 false，设为 true
  会在绑定期报错（scheme 是明文，TLS 不会因此打开）。
- 其他 scheme：绑定期报不支持（连接循环也会拒绝它）。

| 键 | 类型 | 默认值 | 行为 |
|---|---|---|---|
| `tls.enabled` | bool | false | 构建并应用下面这组自定义 TLS 配置；它本身不开关 TLS。 |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS 客户端证书对；仅 `tls.enabled=true` 时生效。 |
| `tls.ca-file` | string | "" | 校验 broker 的 CA；仅 `tls.enabled=true` 时生效。 |
| `tls.server-name` | string | "" | SNI / 校验名；仅 `tls.enabled=true` 时生效。 |
| `tls.insecure-skip-verify` | bool | false | 跳过校验（禁止用于生产）；仅 `tls.enabled=true` 时生效。 |

### 3.3 Consumer 身份

| 键 | 类型 | 默认值 | 行为 |
|---|---|---|---|
| `group` | string | "" | 共享订阅组。空 = 普通订阅；非空把每个 topic 映射为 `$share/<group>/<topic>`。不能包含 `/`（配置绑定时报错）。 |
| `topics` | list | — | **必填**（至少一个）；每个 topic 以 QoS 1 订阅。 |

## 4. 治理与可观测

- service label 为 `mqtt:<脱敏后 broker>`——`broker` 字符串经 `RedactURL`
  脱敏，是入站治理规则匹配用的 label。入站准入包含限流、bulkhead 与故障注入；
  熔断只在出站侧。
- 每次投递声明 operation（`messaging.system=mqtt`、`messaging.operation=process`、
  topic 作为 detail），由入站 handle 产出 span、耗时指标、活跃请求 gauge 与
  access 日志。
- access 日志 tag 为 `mqtt.access`。
- 自定义 Driver 可在 `DefaultDriver` 上设置 `Observe` 覆盖方向级 OTel observer；
  否则 starter 会为 `go-spring.org/starter-mqtt/consumer` scope 创建默认实现。

## 5. 健康探针

`(*Consumer).Ping` 在调用方 ctx 下调用 autopaho 的 `AwaitConnection`；调用方
未给 deadline 时以 1s 为界。连接在线时立即返回；连接断开时阻塞到 autopaho
重连成功或预算耗尽。Indicator 不设置 `Groups`，由 collector 默认归入
readiness + startup，绝不会进入 liveness。

## 6. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动报 `mqtt client connect failed` | broker 不可达、凭据/TLS 错误 | 修复连通性或配置；启动等待只在 `ping=true` 时运行。确认 broker URL scheme 与 `tls.enabled` 与预期 TLS 模式一致。 |
| 启动挂起 | `ping=true`、地址被黑洞且 `ping-timeout` 过大 | 关闭 `ping` 或调小 `ping-timeout`。 |
| 重连风暴 / 客户端被踢 | `client-id` 重复 | 每条活跃连接使用不同 id（或留空，由 broker 分配）。 |
| 绑定报 `tls.enabled=true adds no TLS` | 明文 scheme（`tcp`/`mqtt`/`ws`/无 scheme）配了 `tls.enabled=true` | 改用 TLS scheme（`ssl`/`tls`/`mqtts`/`mqtt+ssl`/`tcps`/`wss`），或关掉 `tls`；TLS 只由 broker URL scheme 决定。 |
| 绑定报 `tls.enabled=false ignores the custom tls keys` | TLS scheme 下配了 `tls.ca-file`/`cert-file`/`key-file`/`server-name`/`insecure-skip-verify` 但 `tls.enabled=false` | 设 `tls.enabled=true` 加载这些键，或删掉自定义键改用 Go 默认 TLS 配置。 |
| 绑定报 `unsupported broker scheme` | `broker` URL scheme 不在支持列表（或地址少了 `//` 被解析成 scheme） | 使用 `tcp`/`mqtt`/`ws`/`ssl`/`tls`/`mqtts`/`mqtt+ssl`/`tcps`/`wss`；无 scheme 写成 `//host:port`。 |
| 消息被治理 warning 丢弃 | 准入拒绝了投递 | MQTT 无法 nack；调整限额或接受丢弃。 |
| handler 失败从不重投 | MQTT 没有应用级 nack | 在 handler 内构建重试/死信。 |
| 重连后订阅丢失 | — | consumer 每次重连都会恢复订阅；检查重连日志。 |
| 无 trace/指标 | 未导入 `starter-otel` | 入站 handle 与连接状态计数依赖 OTel 全局。 |

## 7. 设计说明

- 每个实例默认注册健康探针（`health=true`）：名 `mqtt-consumer:<name>`，
  probe 为 `(*Consumer).Ping`。
- 原始连接管理器是包私有的：Consumer 是唯一入口。
- 自定义 `Driver` 只替换 consumer 的连接组装；治理仍在上一层，即 Consumer bean。
