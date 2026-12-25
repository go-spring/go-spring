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
              └─ Provide(newPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

newPublisher
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateConn：TLS 构建、amqp.Dial/DialConfig、连接状态桥接
  3. ping=true 时 common.Probe；失败会关闭连接并中止启动
  4. 在连接之上构建治理链，再构建发布链（EnsureID + 压测标记）

Close（gs 销毁）
  关闭所有懒加载的 channel，再关闭连接。
```

## 2. 发布路径

`Publish(ctx, topic, msg)`：

1. envelope 转为 `amqp.Publishing`：payload、headers、AMQP `MessageId`
   （envelope 的唯一 id），以及放在保留头 `x-msg-key` 中的排序 key。
2. 懒加载 topic 对应的 channel 并声明队列；每个 topic 保留一个 channel。
3. OTel propagator 向 headers 注入 W3C trace context；traffic propagator 打上
   压测标记（未接相应可观测设施时均为 no-op）。
4. 消息走发布链，再走治理链：可观测 → 限流/熔断 → 放火 →
   默认交换机上的 `PublishWithContext`，队列名作为 routing key。

重试默认保持零次（恰好一次）是刻意的：发布不是幂等的，重试就是第二条消息。
静态基线使用顶层 `timeout`、`connect-timeout` 与 `retry.*` 键。

`(*Publisher).Conn` 是原始 `*amqp.Connection`；经它发布将绕过治理链。

## 3. 配置键

所有键位于 `spring.messaging.publisher.<name>.` 下。

### 3.1 连接与探针

| 键 | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须为 `rabbitmq`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.rabbitmq.producer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.rabbitmq.producer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.publisher` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `url` | string | — | **必填**；AMQP URL。TLS 用 `amqps://` 或 `tls.enabled=true`。 |
| `vhost` | string | "" | 覆盖从 URL 解析出的虚拟主机。 |
| `heartbeat` | duration | `10s` | 连接心跳间隔；`0` 使用服务端默认。 |
| `ping` | bool | false | 启动连通性检查：driver 返回后打开并关闭一个 channel；失败则中止启动。没有 `ping-timeout` 键——SDK 的 channel 调用不接受 ctx。 |
| `health` | bool | true | 贡献就绪/启动探针（`rabbitmq-producer:<name>`，探针 = `(*Publisher).Ping`）。 |

### 3.2 TLS

| 键 | 类型 | 默认 | 行为 |
|---|---|---|---|
| `tls.enabled` | bool | false | 开启传输加密。 |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS 客户端证书对。 |
| `tls.ca-file` | string | "" | 校验服务端所用的 CA。 |
| `tls.server-name` | string | "" | SNI / 校验名。 |
| `tls.insecure-skip-verify` | bool | false | 跳过校验（严禁生产使用）。 |

### 3.3 治理基线

| 键 | 类型 | 默认 | 行为 |
|---|---|---|---|
| `timeout` | duration | 未设 | 无推送规则时使用的静态调用超时。 |
| `connect-timeout` | duration | 未设 | 静态的每轮建连预算。 |
| `retry.*` | block | 无 | 静态重试计划；缺省 = 恰好一次。 |

## 4. 治理与可观测

- 服务 label 为 `rabbitmq:<vhost>`（设置了 `vhost` 时），否则为
  `rabbitmq:<url>`。相同 label 的 publisher 实例共享限流/熔断状态。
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
| 发布被重试/重复 | 声明了 `retry.*` | 发布不幂等；移除重试计划。 |
| 治理规则不生效 | 通过 `Publisher.Conn` 发布或 `SetPublishWrapper` 截断了链 | 使用 `Publish`；自定义层必须委托给它收到的链头。 |
| 无 trace/指标 | 未引入 `starter-otel` | executor 与连接状态计数器依赖 OTel 全局设施。 |

## 6. 设计说明

- 默认每个实例注册健康探针（`health=true`）：名 `rabbitmq-producer:<name>`，
  探针为 `(*Publisher).Ping`（打开并关闭一个 channel，受调用方 ctx 约束），
  经 collector 默认归入就绪 + 启动组（绝不放存活组）。
- `Conn` 保持导出：抽象之外的 AMQP 能力（交换机、publisher confirm）需要真实
  连接。
- 自定义 `Driver` 只替换 producer 连接装配；治理仍在上一层，即 Publisher bean。
