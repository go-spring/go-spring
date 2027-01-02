# starter-mqtt producer — 使用参考

MQTT 出站 starter 的详细参考。总览：[README_CN.md](README_CN.md)。入站侧：
[../consumer](../consumer)。连接键、TLS 与消息约定通过 [../common](../common)
与 consumer 共享。

**激活条件**：导入本包并声明至少一个 `spring.messaging.publisher.<name>`
属性。模块为 `gs.Module(gs.OnProperty("spring.messaging.publisher"))`；只有
`backend` 为 `mqtt` 的条目会被认领。每个条目成为一个 `messaging.Publisher`
bean。每个实例默认还注册一个就绪/启动健康探针（名 `mqtt-producer:<name>`）；
`health=false` 可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-mqtt/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) 触发
        └─ conf.BindByBackend("${spring.messaging.publisher}", "mqtt")
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreatePublisher → common.Dial：broker URL、MQTT 5 选项（client id、
     凭据、clean start、keep-alive、connect timeout、TLS）、连接生命周期
     日志/计数桥
  3. 快速失败（可选）：ping=true 时按 ping-timeout 有界等待首次连接；
     broker 不可达、凭据错误或 TLS 不匹配会中止启动，并断开半开的连接管理器
  4. 在管理器之上构建治理链，再在其上构建发布链（EnsureID + 压测标记）

Close（gs destroy）
  链头 Release()：先释放 executor，再以 1s 宽限断开连接。Close 幂等：重复调用
  返回首次结果，不再操作连接。
```

启动连通性由 `ping` 控制（默认 false）：开启后构造期等待一次首次 broker
连接，由 `ping-timeout` 界定；否则连接异步建立，broker 问题在首次
publish/consume 时暴露。

## 2. 发布路径

`Publish(ctx, topic, msg)`：

1. envelope 的 headers 与排序 key 变成 MQTT 5 user properties（`Key` 走保留
   属性 `x-msg-key`）。
2. 配置的 OTel propagator 把本次尝试的 trace context 注入 user properties；
   traffic propagator 写入压测标记（未接对应 instrumentation 时均为 no-op）。
3. 消息先经发布链，再经治理链：observe → 限流/熔断 → fault →
   `ConnectionManager.Publish`（QoS 1）。

默认重试为零（恰好一次），这是刻意设计：发布不是幂等的，重试等于第二条消息。治理 `retry.*`
同样不会重发，除非实例设 `retry-writes=true`（只对调用方保证幂等的发布开启），并自己承担重复的后果。
静态基线放在 `governance.*` 下，与顶层 MQTT 拨号键（含 `connect-timeout`）分开；该块只含 `timeout` 与 `retry.*`。

## 3. 配置键

所有键位于 `spring.messaging.publisher.<name>.` 下。

### 3.1 连接

| 键 | 类型 | 默认值 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须为 `mqtt`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.mqtt.producer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.mqtt.producer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.publisher` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `broker` | string | — | **必填**；如 `tcp://host:1883`。URL scheme 选择传输：`tcp`、`mqtt`、`ws`（或无 scheme）为明文；`ssl`、`tls`、`mqtts`、`mqtt+ssl`、`tcps`、`wss` 走 TLS。绑定期校验方案与 TLS 的一致性：未知 scheme、明文 scheme + `tls.enabled=true`、TLS scheme + 自定义 `tls.*` 键但 `tls.enabled=false` 都会报错（见 §3.2）。 |
| `client-id` | string | "" | 呈现给 broker 的 client id；留空则由 MQTT 5 broker 分配一个（CONNACK 返回 `AssignedClientID`）。**每条活跃连接必须唯一。** |
| `username` / `password` | string | "" | broker 认证。 |
| `clean-session` | bool | true | 只在首次连接设置 MQTT 5 Clean Start：true 在首次连接时丢弃已有会话状态；同一管理器之后的重连使用 Clean Start false。 |
| `keep-alive` | duration | `30s` | PING 间隔；按 16 位秒数传输，必须落在 `0`–`65535s`，越界在绑定期报错。 |
| `connect-timeout` | duration | `10s` | 单次 broker 连接超时；`0` 回落到 autopaho 的 10s 默认值（不是不设界）。 |
| `ping` | bool | false | 启动连通性检查：管理器创建后等待一次首次连接，由 `ping-timeout` 界定；失败会断开管理器并让启动失败。 |
| `ping-timeout` | duration | `1500ms` | 单次启动连接等待预算。 |
| `health` | bool | true | 注册就绪/启动探针（`mqtt-producer:<name>`，probe = `(*Publisher).Ping`）。 |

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

### 3.3 治理基线

| 键 | 类型 | 默认值 | 行为 |
|---|---|---|---|
| `governance.timeout` | duration | unset | 无推送规则时的静态调用超时。 |
| `governance.retry.*` | block | none | 静态重试计划；缺省即恰好一次。只有 `retry-writes=true` 时才对发布生效。 |
| `retry-writes` | bool | false | 解除发布的不重试保护：只有设为 true，治理重试才会重发；未设时重试规则不会重发；设置后重复发送由配置者负责。 |

## 4. 治理与可观测

- service label 为 `mqtt:<脱敏后 broker>`——`broker` 字符串经 `RedactURL`
  脱敏，是出站治理规则匹配用的 label；每个 publisher 实例拥有自己的治理链与
  熔断状态。
- 每次发布声明 operation（`messaging.system=mqtt`、`messaging.operation=send`、
  topic 作为 detail），由 executor 产出 span、耗时指标、调用计数与 access 日志。
- access 日志 tag 为 `mqtt.access`。
- 自定义 Driver 可在 `DefaultDriver` 上设置 `Observe` 覆盖方向级 OTel observer；
  否则 starter 会为 `go-spring.org/starter-mqtt/producer` scope 创建默认实现。

## 5. 健康探针

`(*Publisher).Ping` 在调用方 ctx 下调用 autopaho 的 `AwaitConnection`；调用方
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
| 发布被重试/重复 | 声明了 `governance.retry.*` 且 `retry-writes=true` | 发布非幂等，保持 `retry-writes=false` 或删除重试计划。 |
| 无 trace/指标 | 未导入 `starter-otel` | executor 与连接状态计数依赖 OTel 全局。 |

## 7. 设计说明

- 每个实例默认注册健康探针（`health=true`）：名 `mqtt-producer:<name>`，
  probe 为 `(*Publisher).Ping`。
- 原始连接管理器是包私有的：Publisher 是唯一入口。
- 自定义 `Driver` 只替换 producer 的连接组装；治理仍在上一层，即 Publisher bean。
