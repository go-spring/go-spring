# starter-rabbitmq 使用说明 — 参考手册

详细使用参考。概览见 [README.md](README.md)。所有行为声明均已对照 starter 源码
（`config.go`、`starter.go`、`messaging.go`、`publisher.go`、`driver.go`）与可运行的
[example/](example/) / [example-otel/](example-otel/) 核对。**AMQP 0-9-1 语义
（exchange、routing key、队列持久化、publisher confirms、心跳）见
[RabbitMQ 官方文档](https://www.rabbitmq.com/docs)** —— 本文只写 go-spring 的增量。

**激活条件**：模块经 `gs.OnProperty("spring.messaging")` 注册 [starter.go:34] ——
前缀匹配，出现任意 `spring.messaging` 配置即激活。仅多实例：每个条目是一个实例，`backend` 值选择实现。无 `__default__` 单例。

---

## 1. 完整工程示例

一个包含 publisher 与一对竞争消费者的服务（经 messaging driver），并保留裸连接
作为 driver 未建模 AMQP 特性的逃生口。文件树：

```
demo/
├── go.mod
├── main.go
├── messaging_app.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖）：

```
require (
    github.com/rabbitmq/amqp091-go  v1.10.0
    go-spring.org/spring             v1.3.x
    go-spring.org/starter-rabbitmq   latest
    go-spring.org/starter-actuator   latest   // 可选：探针 + /metrics
    go-spring.org/starter-otel       latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    _ "demo/messaging_app" // 应用接线在此

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-rabbitmq"
)

func main() { gs.Run() }
```

**messaging_app.go** —— 经 driver 的 publisher + consumer，加一次声明+观测的裸发布：

```go
package messaging_app

import (
    "context"

    amqp "github.com/rabbitmq/amqp091-go"
    "go-spring.org/cloud/messaging"
    "go-spring.org/log"
    "go-spring.org/spring/gs"

    StarterRabbitMQ "go-spring.org/starter-rabbitmq"
)

type App struct {
    Conn *amqp.Connection `autowire:"demo"`
}

func init() {
    // 导出为 Rooter，使容器在 prod 也实例化它（gs 只装配根可达 bean）。
    gs.Provide(&App{}).Export(gs.As[gs.Rooter]())

    // driver 把连接适配为 broker 中立的 messaging.Driver；
    // 应用代码此后只依赖 messaging.Publisher / messaging.Subscriber。
    gs.Provide(StarterRabbitMQ.NewDriver, gs.TagArg("demo"))
}

// Init 在注入完成后运行（gs.Rooter）：启动竞争消费者。
func (a *App) Init(ctx context.Context) error {
    // driver 提供的 publisher：trace context 与插桩自动生效。
    b := StarterRabbitMQ.NewDriver(a.Conn, nil)
    pub, err := b.NewPublisher(ctx, "orders.created")
    if err != nil { return err }
    if err := pub.Publish(ctx, &messaging.Message{
        Key: "order-42", Payload: []byte(`{"id":42}`),
        Headers: map[string]string{"origin": "demo"},
    }); err != nil { return err }

    // 竞争消费者：同一队列上的两个 subscriber 分摊投递。
    for i := 0; i < 2; i++ {
        sub, err := b.NewSubscriber(ctx, "orders.created", "")
        if err != nil { return err }
        if err := sub.Subscribe(ctx, handle); err != nil { return err }
    }

    // 裸路径逃生口：在自开 channel 上做 exchange 路由。此路径无声明、无治理、
    // 无观测（见 §2.4）。
    ch, err := a.Conn.Channel()
    if err != nil { return err }
    defer ch.Close()
    if err := ch.ExchangeDeclare("logs", "direct", false, true, false, false, nil); err != nil {
        return err
    }
    return ch.PublishWithContext(ctx, "logs", "info", false, false,
        amqp.Publishing{Body: []byte("routed"), ContentType: "text/plain"})
}

func handle(ctx context.Context, msg *messaging.Message) error {
    log.Info(ctx, log.TagAppDef, "got message", log.String("key", msg.Key), log.Any("headers", msg.Headers), log.String("body", msg.Payload))
    return nil // 返回 error → Nack(requeue)，见 §2.3
}
```

**conf/app.properties** —— 完整注释配置面：

```properties
spring.messaging.demo.backend=rabbitmq

# --- rabbitmq（第二个实例即 spring.messaging.<b>.* 等）------------------------
spring.messaging.demo.url=amqp://guest:guest@127.0.0.1:5672/
spring.messaging.demo.vhost=
spring.messaging.demo.heartbeat=10s

# TLS（默认关；amqps:// URL 也会隐式启用）：
#spring.messaging.demo.tls.enabled=true
#spring.messaging.demo.tls.ca-file=/etc/ssl/rabbit-ca.pem
#spring.messaging.demo.tls.cert-file=/etc/ssl/rabbit-client.pem
#spring.messaging.demo.tls.key-file=/etc/ssl/rabbit-client.key
#spring.messaging.demo.tls.server-name=rabbit.example.com
#spring.messaging.demo.tls.insecure-skip-verify=false

# --- actuator + otel（与 example-otel/conf/app.properties 同 key）------------
spring.actuator.addr=:9370
spring.observability.enable=true
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
```

**broker 启动**（与示例 docker-compose.yml 同镜像）：

```bash
docker run -d --name demo-rabbit -p 127.0.0.1:5672:5672 -p 127.0.0.1:15672:15672 rabbitmq:3-management
# 或：cd starter-rabbitmq/example && docker compose up -d
```

**验证**（与 example/main.go 的 `-manual` 模式同构，其在 :9090 提供 /publish、
/consume）：

```bash
cd starter-rabbitmq/example && ./check.sh        # 完整冒烟：默认 exchange、direct
                                                  # exchange、QoS+手动 ack
# 或交互式：
docker compose up -d && sleep 10
go run . -manual
curl http://127.0.0.1:9090/publish    # OK
curl http://127.0.0.1:9090/consume    # value
```

---

## 2. 装配与时序

### 2.1 bean 生命周期时间线

```
import starter-rabbitmq
  └─ gs.Module(gs.OnProperty("spring.messaging")) 注册 group               [starter.go:34]
        │
gs.Run()
  ├─ 绑定：conf.BindByBackend 遍历 spring.messaging.publisher|consumer → 每个条目
  │   一份 Config；Provide newPublisher / newConsumer，以条目名命名        [starter.go:54,72]
  ├─ 每个方向 bean：
  │   ├─ 可选 Driver bean（无则用内置 DefaultDriver）                        [starter.go:48-51]
  │   ├─ Driver.CreateConn = DefaultDriver.Dial：TLS 构建 + amqp.Dial/DialConfig ——
  │   │   TCP + AMQP 握手同步完成：错误 URL / 错误凭据 / TLS 不匹配都在启动期
  │   │   失败，而非首次 publish 时                                        [driver.go:76-110]
  │   ├─ 同一个 Dial 把 NotifyClose/NotifyBlocked 桥接进 go-spring 日志与连接指标
  │   │   （amqp091 关闭连接时关闭 channel，goroutine 自然退出）
  │   └─ 再探测（ping=true 时）：打开并关闭一条探测 channel，确认 AMQP 层可用；
  │       失败则关闭连接并让启动失败
  ├─ 就绪：原始连接可通过 Publisher.Conn / Consumer.Conn 拿到
  └─ SIGTERM：Publisher.Close / Consumer.Stop → conn.Close()，同时排空
      notifier goroutine                                     [publisher.go:121, consumer.go:182]
```

### 2.2 两侧都接治理

方向 bean 各自从注入的 `*governance.Runtime`（`center`）构建自己的治理对象：

- **出站链**（发布）：最外层 observe，内部 resilience（限流/熔断），最内层 fault，落在裸适配器上。picker 为 nil——RabbitMQ 自己负责寻址，故不组装负载均衡层。
- **入站句柄**（投递）：observe → admission（限流/并发/放火）→ handler。

```
Publish:  driver Publish → chain（observe → 限流/熔断 → 放火）→ 裸 publish
Consume:  delivery → inbound（observe → admission → fault）→ handler
```

`center` 必填（成功启动的应用里绝不为 nil），所以两个句柄始终存在；规则是否生效由推送的治理文档决定，而不是 starter。

**不在守卫内**：裸调 `ch.PublishWithContext` / `ch.Get`、queue/exchange 声明与 ack——直接走连接的操作会绕过两条边。

### 2.3 一次 publish 与一次 consume 逐层走读（driver 路径）

Publish [publisher.go:108-121]：

1. 信封 → `amqp.Publishing`：`Body` ← Payload、`Headers` ← 字符串头
   （toAMQPTable，空则 nil）、`MessageId` ← 信封的 `message-id`、`Key` ← 保留的
   `x-msg-key` 头。MessageId 是消息唯一 id，不是排序键。
2. 若 `traffic.IsLoadTest(ctx, prop)`，标记写入 AMQP header `x-traffic`，
   让消费侧识别压测流量。
3. driver 的受治理 publisher 声明该 publish 的身份（`chain.Operation`，见
   publisher.go）并经 `chain.Run` 运行调用。executor 是唯一的发射点：
   打开 "publish" span、经裸适配器把 W3C trace 上下文注入 `pub.Headers`
   （traceparent 因此携带该 span）、记录
   `messaging.client.operation.duration` 与单次尝试级的
   `messaging.client.attempt.duration`，并写访问日志。
4. `PublishWithContext` 发往默认 exchange（`""`），队列名即 routing key；结果由
   observer 记录。

Consume [consumer.go:131-171]：

1. handler 先包 `messaging.Recover` —— panic 转为正常 error 路径，不再
   冲散 SDK goroutine。
2. `Consume(autoAck=false)`；后台循环 range delivery channel。
3. 每条投递：先从 delivery headers 提取上游 W3C trace（`extractW3C`），再声明
   consume 的身份，然后经消费者的入站句柄（`Consumer.inb`）运行：observe → admission →
   handler——"consume" span、指标与访问日志来自声明；load-test 标记从 AMQP headers
   读回并写进同一个 ctx。
4. `fromDelivery` 反向映射：`Key` ← 保留的 `x-msg-key` 头、仅字符串值的 headers、
   `Timestamp` ← 投递时间戳。
5. handler 出错 → Error 日志 + `Nack(multiple=false, requeue=true)`（broker 重投）；
   治理**拒绝** → Warn 日志 + 有界等待（已知时用 `RetryAfter`）后同样的 requeue——等待期间
   消息保持 unacked，避免 requeue 热循环；
   成功 → `Ack(false)`。ack/nack 失败会记 WARN（有重投风险）。

### 2.4 裸路径 = 逃生口

任何直接驱动裸 `*amqp.Connection` 的操作——`ch.PublishWithContext`、`ch.Get`、exchange、
binding、QoS、手动 ack——都**不被声明、治理或观测**。这是为 messaging 抽象未建模的 AMQP
特性准备的逃生口。不存在第二套手动追踪入口：受治理、被观测的流量请走 Driver。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.messaging.<name>.*`。自有 value tag 5 个（config.go:28-55）
加 `driver` 与共享 security（6 个）块共 12 个；必填 1 个（`url`）。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `backend` | string | — | **必填**；必须为 `rabbitmq`，用于选择实现。 | — |
| `url` | string | — | **必填**（`expr:"$ != ''"`，config.go:33）。`amqp://` 或 `amqps://`；仅 `amqps://` scheme 也会强制走 TLS 配置拨号分支 [driver.go:69-72]。 | 为空 → 绑定报错；凭据/TLS 错 → **启动失败**（同步拨号）。 |
| `vhost` | string | "" | 传入 `amqp.Config`，覆盖从 URL 解析出的 vhost [driver.go:72-76]。同时进入 observer 的 service label。 | URL 与 vhost 冲突 → 启动期 AMQP 握手错误。 |
| `heartbeat` | duration | 10s | `>0`（或有 TLS/vhost）使 `amqp.Dial` → `amqp.DialConfig` 并携带 `Heartbeat` [driver.go:72-80]。`0` = URL/服务端默认。⚠ 非默认 heartbeat 会把普通拨号也切到 DialConfig 分支，值仍生效。 | 过低 → 高负载下误判断连；0 → 服务端默认可能超过 TCP 空闲超时。 |
| `ping` | bool | false | 可选：启动期打开并关闭一条探测 channel，确认 AMQP 层可用 [starter.go:148-158]。 | true → TCP 通但 AMQP 层坏的端点会中止启动；false → 首次 channel/publish 才暴露。 |
| `tls.enabled` | bool | false | 与 `amqps://` 隐式等效；显式开启后把构建的 `*tls.Config` 接进拨号 [driver.go:69-79]。 | 明文 `amqp://` + `tls.enabled=true` → 对 cleartext 端口跑 TLS → 启动报错。 |
| `tls.ca-file` / `cert-file` / `key-file` | string | "" | 自定义 CA / mTLS 证书对，由共享 `security` 块加载（跨 starter 统一 key，config.go:44-48）。 | 文件缺失 → 启动期 TLS 构建失败 [driver.go:64-68]。 |
| `tls.server-name` | string | "" | SNI/校验名覆盖。 | 不匹配 → 启动期 x509 hostname 错误。 |
| `tls.insecure-skip-verify` | bool | false | 跳过证书校验。 | 生产置 true = 静默 MITM 暴露。 |
| `timeout` | duration | `""` | **发布**的静态调用超时，仅在没有推送治理规则时使用。 | — |
| `connect-timeout` | duration | `""` | 发布的静态建连预算（每次尝试）。 | — |
| `retry.*` | block | 无 | 发布的静态重试计划。不配 = 恰好一次：发布会造成二次消息。 | 配置它会重复投递。 |

治理在两侧生效：**发布**走出站链（observe → 限流/熔断 → 放火）；每条**投递**走入站路径（observe → admission → handler）。被拒绝的投递会先等待（有界，已知时用 `RetryAfter`）再 requeue；等待期间消息保持 unacked，既形成背压也避免 requeue 热循环。

`driver` key 为实例按名指定 Driver bean：不配置 → 装配由按类型注入的可选 Driver bean
（§2.1）或内置 `DefaultDriver` 持有；配置 → 按名注入该 bean，指定的 bean 不存在则启动
失败。当容器中存在多个 Driver bean 时，实例可按名指定：
`spring.messaging.<name>.driver = <bean 名>`（未设置 = 按类型注入唯一 Driver bean）。
不存在家族级回退桶；每个条目就是一个实例（config.go / driver.go）。

已与 `grep -rhoE 'value:"[^"]+"'` 对账：自有 tag 恰为 `${url}`、`${vhost:=}`、
`${heartbeat:=10s}`、`${ping:=false}`、`${tls}`；tls.* 各列来自经
`${tls}` 绑定的共享 cloud 块。

---

## 4. 验证与故障演练

### 4.1 broker 宕机 fail-fast

```bash
docker stop demo-rabbit && go run .   # example 下：broker 停掉跑 ./check.sh
# 启动即中断："failed to dial rabbitmq: ..."（driver.go:86）—— 不是首次使用才
# 懒失败；ping=true 时探测 channel 还能额外拦下 TCP 通但 AMQP 层坏掉的端点（starter.go:69-76）。
```

### 4.2 治理演练（规则会被查询）

两侧都会查询 rabbitmq 服务（label 为 `rabbitmq:<vhost>`，冒号格式；vhost 为空时回落 `rabbitmq:<url>`，starter.go:145）上的规则：

1. driver `Publish` → 走出站链。限流或熔断打开的规则会返回 resilience 哨兵，publish 根本不会进入 channel。
2. 投递的消息 → 走入站句柄。被拒绝（限流/并发/放火）时消息保持 unacked，等待（有界，已知时用 `RetryAfter`）后再 requeue。
3. 自行开 channel 裸调 `PublishWithContext` / `ch.Get` → 不受治理；需要治理的流量请走守卫入口。

### 4.3 消息往返 / 映射字段存活

```bash
curl :9090/publish && curl :9090/consume        # body "value" 存活
```

driver 到 driver 往返：`Payload`、字符串 `Headers`、`Key`（经保留的 `x-msg-key` 头）、
消费侧 `Timestamp` 存活。**丢失项**：生产侧设置的 `msg.Timestamp` 不会写入
`amqp.Publishing.Timestamp` [messaging.go:54-70]；非字符串 header 值消费侧被丢弃
[messaging.go:72-85]；`ContentType`/`DeliveryMode`/优先级未建模 —— driver 消息在
非持久化队列上是瞬态的，broker 重启即丢（见
[durability](https://www.rabbitmq.com/docs/durability)）。

### 4.4 观测量读取

starter 只**声明**；observer 负责**发射**。声明出的 operation 的指标前缀
是 `messaging.client`，其有界标签为 `messaging.system=rabbitmq` 与
`messaging.operation=publish|consume`；无界的 topic 只进 span 属性与日志字段，
**永不**作为指标标签。

- 指标（来自 observer）：`messaging.client.operation.duration`（整次调用）、
  单次尝试级的 `messaging.client.attempt.duration`、`messaging.client.active_requests`，
  以及带 `status` 维度的 `resilience.client.calls`（调用级直方图同样带 `status`）。
  声明出的 `messaging.destination.name=<queue>` 出现在 span/日志上，不在这些标签上。
- span：`publish` / `consume`（以声明出的 operation 命名），经 W3C headers 跨 broker
  串联。
- 访问日志：tag `_app_rabbitmq_access`（`log.RegisterAppTag("rabbitmq","access")`）；
  失败 → Warn，带 topic 的成功 → Debug，无 topic 的成功 → Info。
- 连接状态计数器（starter 本地，**非**逐调用）：
  `messaging.client.connection.state_changes`，属性 `messaging.system=rabbitmq`、
  `state=closed|blocked|unblocked`。
- 用 example-otel 验证：`docker compose up -d`（rabbitmq + jaeger），`go run .` ——
  程序会经 Jaeger API :16686 自验 trace（example-otel/main.go:214-223）。

```bash
curl -s :9370/metrics | grep -E 'messaging_client|rabbitmq'
```

### 4.5 连接生命周期事件

应用运行中杀掉 broker：打出 Warn 日志 `rabbitmq connection closed: code=...
reason=... server=... recover=...` [starter.go:91-92]；内存告警限流时记
`connection blocked` / `unblocked` [starter.go:96-101]。**没有自动重连**，也没有
health indicator —— 进程会在死连接上继续跑。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动失败：`failed to dial rabbitmq` | broker 未起 / URL / 凭据错误 | 同步拨号 fail-fast —— 修环境或 URL（driver.go:86）。 |
| 启动失败：`failed to open probe channel` | TCP 通但 AMQP 层坏（如 vhost/权限错） | 检查该用户的 vhost 权限（仅 `ping=true` 时；starter.go:69-76）。 |
| 启动正常、之后 publish 报错；伴随 close/blocked Warn 日志 | broker 中途挂了；无自动重连 | 重启进程或在裸 bean 上自建重连；盯 `connection closed` Warn。 |
| 消费者收不到消息 | handler 出错 → Nack(requeue) 死循环；查 `rabbitmq driver handler error on %q` Error 日志 | 修 handler；任何 error 都会永久重投 —— 没有 DLQ（consumer.go:162-166）。 |
| broker 重启后消息消失 | driver 队列非持久化且消息瞬态 | 用裸连接做 durable 声明（consumer.go:104；rabbitmq.com/docs/durability）。 |
| 跨服务 `Key`/headers "丢失" | 对端生产者写了原生 AMQP 路由头 / 非字符串值消费侧被丢弃 | 信封 headers 仅字符串；Key 走保留的 `x-msg-key` 头。 |
| driver 无 trace/指标 | 未 import starter-otel | 加上；否则 OTel 全局是静默 no-op（见 starter-otel）。 |
| 期望 publish 返回守卫/哨兵 | 没有规则匹配该服务 label，或解析出的策略全零 | 为 `rabbitmq:<vhost>` 配置规则源；链已接好，规则才让它生效（§4.2）。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 10（自有 4 + tls 6） |
| 其中必填 | 1（`url`） |
| quickstart 前置外部依赖 | 1（RabbitMQ） |
| "注意/坑"条数 | 6 |

设计嫌疑（供裁决台账；自上轮审计以来无已修复项）：

- driver 硬编码队列声明（非持久化、非排他）且无配置逃生口（consumer.go:104）——
  默认即 broker 重启丢数据。
- `Key` 走保留 header 而非 AMQP 原生 routing key；routing 未被 driver 建模。
  `MessageId` 承载信封的唯一 `message-id`，不再承载排序键。
- `Ack/Nack` 失败记 WARN（consumer.go:156-167）—— 若 handler 成功仍被重投，先查日志
  （有重投风暴风险）。
- 生产侧 `msg.Timestamp` 未写入 `amqp.Publishing.Timestamp`（messaging.go:54-70）。
- 非字符串 AMQP header 值消费侧被静默丢弃（messaging.go:72-85）。
- 消费侧拒绝处理会在有界等待期间保持消息 unacked 后才 requeue；被拒消息积压较多时，
  该循环会串行化处理（设计上的背压，但调 prefetch 时需要知道）。
