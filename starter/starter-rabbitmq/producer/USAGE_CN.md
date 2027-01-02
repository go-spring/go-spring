# starter-rabbitmq producer — 使用参考

RabbitMQ 出站 starter 的详细参考。概览见 [README_CN.md](README_CN.md)。
入站侧见 [../consumer](../consumer)。连接配置与消息标识通过
[../common](../common) 与 consumer 共享。

**激活条件**：引入包，并至少声明一个 `spring.messaging.publisher.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.publisher"))`；只有
`backend=rabbitmq` 的条目会被认领。每个条目成为一个 `messaging.Publisher` bean。
每个实例默认还注册一个就绪/启动健康探针（名为 `rabbitmq-producer:<name>`）；
`health=false` 可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-rabbitmq/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) 触发
        └─ conf.BindByBackend("${spring.messaging.publisher}", "rabbitmq")
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateConn：TLS 构建、amqp.DialConfig、连接状态桥接
  3. ping=true 时 common.Probe；失败会关闭连接并中止启动
  4. 在连接之上构建治理链，再构建发布链（EnsureID + 压测标记）
  5. 启动连接监督协程：观察当前连接的 NotifyClose；断开后记录告警、丢弃缓存
     channel，并经同一个 Driver 重拨（固定间隔 1s 重试，直到成功或 Close）

Close（gs 销毁）
  先取消生命周期 ctx（停掉监督/重连循环及其拨号），再链头 Release()：关闭
  所有懒加载的 channel 与当前连接，并关闭治理 executor；等待监督协程退出。
```

## 2. 发布路径

`Publish(ctx, topic, msg)`：

1. envelope 转为 `amqp.Publishing`：payload、headers、AMQP `MessageId`
   （envelope 的唯一 id），以及放在保留头 `x-msg-key` 中的排序 key。
2. 消息走发布链，再走治理链：可观测 → 限流/熔断 → 放火。
3. 在受治理的调用内部懒加载队列对应的 channel 并声明队列；每个队列保留一个 channel。缓存的 channel 已关闭或连接已换新时丢弃旧 channel，在当前连接上重开。channel 打不开时本次调用失败，并按发布失败记录。
4. OTel propagator 向 headers 注入 W3C trace context，traffic propagator 打上
   压测标记（未接相应可观测设施时均为 no-op），然后经默认交换机上的
   `PublishWithContext` 发送，队列名作为 routing key。

重试默认保持零次（恰好一次）是刻意的：发布不是幂等的，重试就是第二条消息。治理 `retry.*`
同样不会重发，除非实例设 `retry-writes=true`（只对调用方保证幂等的发布开启），并自己承担重复的后果。
静态基线使用顶层 `timeout` 与 `retry.*` 键。

连接断开后由监督协程后台重拨；中断期间 `channel()` 看到连接已关直接返回错误（`Publish` 不会静默重发，也不阻塞等待恢复），恢复后的下一次 `Publish` 自动成功。

`(*Publisher).Conn()` 返回当前的原始 `*amqp.Connection`；经它发布将绕过治理链。重连会换新指针，不要跨重连长期持有旧值。

## 3. 配置键

所有键位于 `spring.messaging.publisher.<name>.` 下。

### 3.1 连接与探针

| 键 | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须为 `rabbitmq`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.rabbitmq.producer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.rabbitmq.producer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.publisher` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `url` | string | — | **必填**；AMQP URL。URL scheme 决定传输：`amqps://` 协商 TLS，`amqp://` 明文。 |
| `vhost` | string | "" | 覆盖从 URL 解析出的虚拟主机。 |
| `heartbeat` | duration | `10s` | 连接心跳间隔；`0` 由 SDK 的 DialConfig 填成 `10s`（不是服务端默认）；负值在绑定期报错。 |
| `ping` | bool | false | 启动连通性检查：driver 返回后打开并关闭一个 channel；失败则中止启动。没有 `ping-timeout` 键——SDK 的 channel 调用不接受 ctx。 |
| `health` | bool | true | 贡献就绪/启动探针（`rabbitmq-producer:<name>`，探针 = `(*Publisher).Ping`）。 |

### 3.2 TLS

TLS 本身由 `url` 的 scheme 决定，`tls.enabled` 只决定是否加载下面这组自定义 TLS
配置：

- `amqps://` + `tls.enabled=true`：用下面这组配置建立 TLS 握手。
- `amqps://` + `tls.enabled=false`：仍然走 TLS，但用 SDK 默认 TLS 配置（来自
  URI query 或系统根证书），下面这些键被忽略。
- `amqp://`：无论 `tls.enabled` 如何都是明文。

| 键 | 类型 | 默认 | 行为 |
|---|---|---|---|
| `tls.enabled` | bool | false | 构建并应用下面这组自定义 TLS 配置；它本身不开关 TLS。 |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS 客户端证书对；仅 `tls.enabled=true` 时生效。 |
| `tls.ca-file` | string | "" | 校验服务端所用的 CA；仅 `tls.enabled=true` 时生效。 |
| `tls.server-name` | string | "" | SNI / 校验名；仅 `tls.enabled=true` 时生效。 |
| `tls.insecure-skip-verify` | bool | false | 跳过校验（严禁生产使用）；仅 `tls.enabled=true` 时生效。 |

### 3.3 治理基线

| 键 | 类型 | 默认 | 行为 |
|---|---|---|---|
| `timeout` | duration | 未设 | 无推送规则时使用的静态调用超时。 |
| `retry.*` | block | 无 | 静态重试计划；缺省 = 恰好一次。只有 `retry-writes=true` 时才对发布生效。 |
| `retry-writes` | bool | false | 解除发布的不重试保护：只有设为 true，治理重试才会重发；未设时重试规则不会重发；设置后重复发送由配置者负责。 |

## 4. 治理与可观测

- 服务 label 为 `rabbitmq:<vhost>`（设置了 `vhost` 时），否则为
  `rabbitmq:<经 RedactURL 脱敏的 url>`。相同 label 的 publisher 实例共享限流/熔断状态。
- 每次发布声明操作（`messaging.system=rabbitmq`、`messaging.operation=send`，
  destination 作为 detail），并在 executor 下运行，产出 span、耗时指标、调用
  计数与访问日志。
- 访问日志 tag 为 `rabbitmq.access`。
- 自定义 Driver 可设置 `DefaultDriver.Observe` 替换方向级 OTel observer；否则
  starter 为 `go-spring.org/starter-rabbitmq/producer` scope 创建一个。

## 5. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `failed to open probe channel` | broker 不可达、认证/TLS 错误、vhost 错误 | 修复连通性或凭据；探针仅在 `ping=true` 时运行。 |
| TLS 握手用默认根证书 / `tls.*` 不生效 | 用了 `amqps://` 但 `tls.enabled=false` | 设 `tls.enabled=true` 以加载自定义 TLS 配置。 |
| 发布被重试/重复 | 声明了 `retry.*` 且 `retry-writes=true` | 发布不幂等；保持 `retry-writes=false` 或移除重试计划。 |
| broker 重启后发布持续失败 | 历史问题；现在连接关闭会触发自动重连 | 看日志 `rabbitmq publisher connection lost; reconnecting` / `rabbitmq publisher reconnected`；恢复前发布返回 connection closed，恢复后下一次发布成功。 |
| 治理规则不生效 | 通过 `Publisher.Conn()` 发布或 `SetPublishWrapper` 截断了链 | 使用 `Publish`；自定义层必须委托给它收到的链头。 |
| 无 trace/指标 | 未引入 `starter-otel` | executor 与连接状态计数器依赖 OTel 全局设施。 |

## 6. 设计说明

- 默认每个实例注册健康探针（`health=true`）：名 `rabbitmq-producer:<name>`，
  探针为 `(*Publisher).Ping`（打开并关闭一个 channel，受调用方 ctx 约束），
  经 collector 默认归入就绪 + 启动组（绝不放存活组）。
- `Conn()` 返回当前原始连接：抽象之外的 AMQP 能力（交换机、publisher confirm）
  需要真实连接；重连会换新指针，不要跨重连长期持有旧值。
- 断线恢复使用固定 1s 重试间隔、无新增配置键，重试不设上限，直到成功或 Close；
  恢复期间不清空或重放业务发布（发布默认只跑一次）。
- 自定义 `Driver` 只替换 producer 连接装配；治理仍在上一层，即 Publisher bean。
