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
              └─ Provide(newPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

newPublisher
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreatePublisher → common.Dial：broker URL、MQTT 5 选项（client id、
     凭据、clean start、keep-alive、connect timeout、TLS）、连接生命周期
     日志/计数桥
  3. 快速失败（可选）：ping=true 时按 ping-timeout 有界等待首次连接；
     broker 不可达、凭据错误或 TLS 不匹配会中止启动，并断开半开的连接管理器
  4. 在管理器之上构建治理链，再在其上构建发布链（EnsureID + 压测标记）

Close（gs destroy）
  链头 Release(true)：先释放 executor，再以 1s 宽限断开连接。
```

启动连通性由 `ping` 控制（默认 false）：开启后构造期等待一次首次 broker
连接，由 `ping-timeout` 界定；否则连接异步建立，broker 问题在首次
publish/consume 时暴露。

## 2. 发布路径

`Publish(ctx, topic, msg)`：

1. envelope 的 headers 与排序 key 变成 MQTT 5 user properties（`Key` 走保留
   属性 `x-msg-key`）。
2. OTel propagator 把 W3C trace context 注入 user properties；traffic
   propagator 写入压测标记（未接对应 instrumentation 时均为 no-op）。
3. 消息先经发布链，再经治理链：observe → 限流/熔断 → fault →
   `ConnectionManager.Publish`（QoS 1）。

默认重试为零（恰好一次），这是刻意设计：发布不是幂等的，重试等于第二条消息。
静态基线放在 `governance.*` 下，因为 `connect-timeout` 已是 MQTT 顶层拨号键。

## 3. 配置键

所有键位于 `spring.messaging.publisher.<name>.` 下。

### 3.1 连接

| 键 | 类型 | 默认值 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须为 `mqtt`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.mqtt.producer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.mqtt.producer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.publisher` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `broker` | string | — | **必填**；如 `tcp://host:1883`，MQTTS 用 `ssl://`。 |
| `client-id` | string | "" | 呈现给 broker 的 client id；空则库自动生成。**每条活跃连接必须唯一。** |
| `username` / `password` | string | "" | broker 认证。 |
| `clean-session` | bool | true | 首次连接的 Clean Start：丢弃已有会话状态。 |
| `keep-alive` | duration | `30s` | PING 间隔。 |
| `connect-timeout` | duration | `10s` | 单次 broker 连接超时；`0` 不设界。 |
| `ping` | bool | false | 启动连通性检查：管理器创建后等待一次首次连接，由 `ping-timeout` 界定；失败会断开管理器并让启动失败。 |
| `ping-timeout` | duration | `1500ms` | 单次启动连接等待预算。 |
| `health` | bool | true | 注册就绪/启动探针（`mqtt-producer:<name>`，probe = `(*Publisher).Ping`）。 |

### 3.2 TLS

| 键 | 类型 | 默认值 | 行为 |
|---|---|---|---|
| `tls.enabled` | bool | false | 开启传输加密。 |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS 客户端证书对。 |
| `tls.ca-file` | string | "" | 校验 broker 的 CA。 |
| `tls.server-name` | string | "" | SNI / 校验名。 |
| `tls.insecure-skip-verify` | bool | false | 跳过校验（禁止用于生产）。 |

### 3.3 治理基线

| 键 | 类型 | 默认值 | 行为 |
|---|---|---|---|
| `governance.timeout` | duration | unset | 无推送规则时的静态调用超时。 |
| `governance.connect-timeout` | duration | unset | 静态每次尝试的连接建立预算。 |
| `governance.retry.*` | block | none | 静态重试计划；缺省即恰好一次。 |

## 4. 治理与可观测

- service label 为 `mqtt:<broker>` —— 即 `broker` 字符串本身。同一 broker 上
  的所有 publisher 实例共享限流/熔断状态。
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
| 启动报 `mqtt client connect failed` | broker 不可达、凭据/TLS 错误 | 修复连通性或配置；启动等待只在 `ping=true` 时运行。 |
| 启动挂起 | `ping=true`、地址被黑洞且 `ping-timeout` 过大 | 关闭 `ping` 或调小 `ping-timeout`。 |
| 重连风暴 / 客户端被踢 | `client-id` 重复 | 每条活跃连接使用不同 id（或留空）。 |
| 发布被重试/重复 | 声明了 `governance.retry.*` | 发布非幂等，删除重试计划。 |
| 无 trace/指标 | 未导入 `starter-otel` | executor 与连接状态计数依赖 OTel 全局。 |

## 7. 设计说明

- 每个实例默认注册健康探针（`health=true`）：名 `mqtt-producer:<name>`，
  probe 为 `(*Publisher).Ping`。
- 原始连接管理器是包私有的：Publisher 是唯一入口。
- 自定义 `Driver` 只替换 producer 的连接组装；治理仍在上一层，即 Publisher bean。
