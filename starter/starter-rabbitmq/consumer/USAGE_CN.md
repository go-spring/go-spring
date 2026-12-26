# starter-rabbitmq consumer — 使用参考

RabbitMQ 入站 starter 的详细参考。概览见 [README_CN.md](README_CN.md)。
出站侧见 [../producer](../producer)。连接配置与消息标识通过
[../common](../common) 与 producer 共享。

**激活条件**：引入包，并至少声明一个 `spring.messaging.consumer.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.consumer"))`；只有
`backend=rabbitmq` 的条目会被认领。每个条目成为一个 `gs.Server`。每个实例默认
还注册一个就绪/启动健康探针（名为 `rabbitmq-consumer:<name>`）；`health=false`
可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-rabbitmq/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) 触发
        └─ conf.BindByBackend("${spring.messaging.consumer}", "rabbitmq")
              └─ Provide(newConsumer, IndexArg name/config/driver/middleware)
                   .Name(name).As[gs.Server]()

newConsumer
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateConn：TLS 构建、amqp.Dial/DialConfig、连接状态桥接
  3. ping=true 时 common.Probe；失败会关闭连接并中止启动
  4. 构建入站 handle（可观测 → 准入 → handler）；用 recover + 可选中间件
     包裹唯一应用 handler

Run  —— 先逐个声明并消费队列，再发就绪信号，然后阻塞到 ctx 取消或 Stop 被调用。
       QueueDeclare 和 Consume 都是同步调用，因此就绪信号表示消费者已经完成绑定，
       绑定失败即启动失败。Run 只负责启动与阻塞；once 保护的清理归 Stop：取消等待、关闭每个
       channel（结束投递流）、等待循环退出并关闭连接；因此 Stop 可重入并返回连接关闭错误。
```

## 2. 投递语义

每个队列在自己的 channel 上消费，每条投递在该 channel 的循环中同步处理：

1. 从 AMQP headers 提取 trace context；traffic propagator 恢复压测标记。
2. 投递走入站 handle：可观测 → 准入（限流/隔离/放火）→ handler。
3. 处理成功则 **ack**。handler 出错或被治理拒绝则 **nack 并 requeue**，
   broker 会重新投递。治理拒绝会先等待（有界，500ms–5s）：RabbitMQ 会把消息
   重新放回队列头部，立即 nack 会空转；未 ack 的消息同时形成背压。

消息映射保留 Key、Payload 与 Headers；排序 key 走保留头 `x-msg-key`，消费时
还原为 `Message.Key`。消息来源队列作为 topic 传给 handler。

RabbitMQ 队列本身就是消费组：没有 group 键。多个实例消费同一队列即形成竞争
消费者。

## 3. 配置键

所有键位于 `spring.messaging.consumer.<name>.` 下。

### 3.1 连接与探针

| 键 | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须为 `rabbitmq`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.rabbitmq.consumer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.rabbitmq.consumer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.consumer` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `url` | string | — | **必填**；AMQP URL。TLS 用 `amqps://` 或 `tls.enabled=true`。 |
| `vhost` | string | "" | 覆盖从 URL 解析出的虚拟主机。 |
| `heartbeat` | duration | `10s` | 连接心跳间隔；`0` 使用服务端默认。 |
| `ping` | bool | false | 启动连通性检查：driver 返回后打开并关闭一个 channel；失败则中止启动。没有 `ping-timeout` 键——SDK 的 channel 调用不接受 ctx。 |
| `health` | bool | true | 贡献就绪/启动探针（`rabbitmq-consumer:<name>`，探针 = `(*Consumer).Ping`）。 |

### 3.2 TLS

| 键 | 类型 | 默认 | 行为 |
|---|---|---|---|
| `tls.enabled` | bool | false | 开启传输加密。 |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS 客户端证书对。 |
| `tls.ca-file` | string | "" | 校验服务端所用的 CA。 |
| `tls.server-name` | string | "" | SNI / 校验名。 |
| `tls.insecure-skip-verify` | bool | false | 跳过校验（严禁生产使用）。 |

### 3.3 消费标识

| 键 | 类型 | 默认 | 行为 |
|---|---|---|---|
| `topics` | list | — | **必填**（至少一个）；要消费的队列。没有 `group`：队列就是消费组。 |

## 4. 治理与可观测

- 服务 label 为 `rabbitmq:<vhost>`（设置了 `vhost` 时），否则为
  `rabbitmq:<url>`。相同 label 的 consumer 实例共享限流/熔断状态。
- 每次投递声明操作（`messaging.system=rabbitmq`、`messaging.operation=process`，
  队列作为 detail），并在入站 handle 下运行，产出 span、耗时指标、活跃请求
  计量与访问日志。
- 访问日志 tag 为 `rabbitmq.access`。
- 自定义 Driver 可设置 `DefaultDriver.Observe` 替换方向级 OTel observer；否则
  starter 为 `go-spring.org/starter-rabbitmq/consumer` scope 创建一个。

## 5. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `failed to open probe channel` | broker 不可达、认证/TLS 错误、vhost 错误 | 修复连通性或凭据；探针仅在 `ping=true` 时运行。 |
| 消息反复快速重投 | handler 持续失败 | requeue 是有意为之；在 handler 内用 `messaging.Retry` / `messaging.DeadLetter` 限制毒消息。 |
| 治理拒绝持续延迟 | 准入拒绝了投递 | 调整限额；consumer 会等待后 requeue，而不是丢弃。 |
| 无 trace/指标 | 未引入 `starter-otel` | 入站 handle 与连接状态计数器依赖 OTel 全局设施。 |

## 6. 设计说明

- 默认每个实例注册健康探针（`health=true`）：名 `rabbitmq-consumer:<name>`，
  探针为 `(*Consumer).Ping`（打开并关闭一个 channel，受调用方 ctx 约束），
  经 collector 默认归入就绪 + 启动组（绝不放存活组）。
- `Conn` 保持导出：抽象之外的 AMQP 能力可直接使用原始连接。
- 自定义 `Driver` 只替换 consumer 连接装配；治理仍在上一层，即 Consumer bean。
