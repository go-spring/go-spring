# starter-nats 使用说明 — 参考手册

详细使用参考。概览见 [README.md](README.md)。所有行为声明均对照 starter 源码
（`starter.go`、`config.go`、`client.go`、`publisher.go`、`driver.go`、`messaging.go`）与可运行的
[example/](example/) / [example-otel/](example-otel/) 核对。**NATS 自身语义（core NATS、
queue group、subject 通配符、drain）见 [nats.go 官方文档](https://docs.nats.io/)**——
本文只写 go-spring 的增量。

**激活方式**：出现任意 `spring.messaging` 配置即激活；`conf.BindByBackend` 只认领 `backend=nats`
的条目，每个 publisher/consumer 条目注册一个名为 `<name>` 的方向 bean：`*Publisher`，或
consumer 的 `gs.Server`。没有条目 = starter 不注册任何 bean。仅多实例；没有 default 桶或单例。

---

## 1. 完整工程示例

生产者与消费者都走 messaging.Driver，并组合 actuator + otel + governance。文件树：

```
demo/
├── go.mod
├── main.go
├── messaging.go
└── conf/
    ├── app.properties
    └── governance.yaml
```

**go.mod**（关键依赖）：

```
require (
    github.com/nats-io/nats.go    v1.38.0
    go-spring.org/spring          v1.3.x
    go-spring.org/starter-nats    latest
    go-spring.org/starter-actuator latest   // 可选：探针 + /metrics 挂载
    go-spring.org/starter-otel     latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "demo/messaging"

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-nats"
    _ "go-spring.org/starter-otel"
)

func main() { gs.Run() }
```

**messaging.go** —— 单连接上的 driver 生产者与消费者：

```go
package messaging

import (
    "context"
    "time"

    "go-spring.org/cloud/messaging"
    "go-spring.org/log"
    "go-spring.org/spring/gs"
)

func init() {
    // starter 已为每个 NATS 连接自动注册一个 messaging.Driver bean，
    // 与连接同名——按名注入即可，无需手工注册。（手工用
    // StarterNats.NewDriver 构造会与自动注册的 bean 冲突。）
    gs.Provide(newConsumer).Export(gs.As[gs.Rooter]())
}

type Consumer struct {
    Sub messaging.Subscriber `autowire:"?"`
}

func newConsumer(drv messaging.Driver) *Consumer {
    sub, err := drv.NewSubscriber(context.Background(), "orders.created", "workers")
    if err != nil {
        panic(err)
    }
    return &Consumer{Sub: sub}
}

func (c *Consumer) Init(ctx context.Context) error {
    return c.Sub.Subscribe(ctx, func(ctx context.Context, m *messaging.Message) error {
        log.Info(ctx, log.TagAppDef, "order received", log.String("payload", string(m.Payload)), log.Any("traceparent", m.Headers["traceparent"]))
        return nil // 返回 error 走 Recover 错误路径
    })
}
```

任意位置发布（HTTP handler、cron、outbox drainer）：

```go
pub, _ := driver.NewPublisher(ctx, "orders.created")
defer pub.Close()
err := pub.Publish(ctx, &messaging.Message{
    Payload: []byte(`{"id":42}`),
    Headers: map[string]string{"tenant": "acme"},
})
```

**conf/app.properties** —— 完整注释配置面：

```properties
spring.messaging.main.backend=nats

# --- nats（多实例：每个 spring.messaging.<name> = 一个方向 bean）---
spring.messaging.main.url=nats://127.0.0.1:4222
spring.messaging.main.name=orders-service        # 参与治理标签 + 服务端连接名
# spring.messaging.main.max-reconnects=-1        # -1 = 无限（默认 60）
# spring.messaging.main.reconnect-wait=2s
# spring.messaging.main.connect-timeout=5s
# 认证（各风格互不冲突，选一种）：
# spring.messaging.main.username=... / password=...
# spring.messaging.main.token=...
# spring.messaging.main.creds-file=/etc/nats/app.creds
# spring.messaging.main.nkey-file=/etc/nats/app.nk
# TLS：spring.messaging.main.tls.enabled=true + ca-file/cert-file/key-file/...

# --- actuator（探针 + metrics 挂载）--------------------------------------------
spring.actuator.addr=:9370

# --- 可观测（starter-otel）------------------------------------------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0        # /metrics 仅经 actuator

# --- 治理（运行时 resilience）----------------------------------------------------
# (the file source is wired in source.go; no property key)
```

**conf/governance.yaml**（§4 演练使用）：

```yaml
spring:
  governance:
    driver: default
    resilience:
      nats:                 # 对应 ResourceLabel 方案，见 §4.3
        rate-limit: 100
        breaker:
          error-threshold: 5
```

**Broker 启动与验证**：

```bash
docker run -d --name nats -p 127.0.0.1:4222:4222 nats:2.10 -js
go run .                                   # driver 订阅后发布
curl -i :9370/healthz                      # actuator 存活
curl -s :9370/metrics | grep -i nats
```

---

## 2. 装配与时序

### 2.1 bean 生命周期时间线

```
import starter-nats
  └─ gs.Module(gs.OnProperty("spring.messaging"))              [starter.go:35]
gs.Run()
  ├─ conf.BindByBackend("${spring.messaging}", "nats")——每个条目都是实例
  │             （value tag；url 经 expr 校验 ≠ ""）
  ├─ 每个条目 name：Provide(newConn, IndexArg(1,ValueArg(name)), IndexArg(2,ValueArg(c)))
  │             .Name(name).Destroy((*Publisher).Close).Caller(1)
  ├─ newConn：Driver bean（由 ${spring.messaging.<name>.driver} 按实例选择："?" = 存在时按类型注入，
  │     配置 = 按 bean 名注入，指定的 bean 不存在则启动失败；无则注册内置（OnMissingBean）
  │     DefaultDriver）→ CreateConn(ctx, name, ConnConfig, center)
  │           （nats.Connect —— 快速失败探针；broker 不可用则中断启动）
  ├─ CreateConn：拨号并返回裸 *nats.Conn；Publisher 随后在其上装配发布链——
  │           身份 + 治理（`nats:<url>` service label；
  │           center.ExecutorFor → inj.WrapClientExecutor(mgr.ExecutorFor("nats", service))）
  ├─ newPublisher：接收注入的 *governance.Runtime——容器唯一注入点，持有
  │           resilience/fault/loadbalance 三个 authority；此后无任何补装配
  ├─ ping 时启动连通性检查（裸 client 的 IsConnected）；失败则销毁该 bean
  │           [driver.go:197-202]
  ├─ Run / 就绪
  └─ SIGTERM：(*Publisher).Close = innerConn.Release(true)：先 exec.Close() 再 Drain
              —— 在途订阅收尾后关闭 socket
```

快速失败：`nats.Connect` 同步完成首次拨号；url/认证错误或 broker 宕机会以
`failed to connect nats: <url>` 中断启动 [driver.go:132-136]。启动后断连会打 Warn
（`nats disconnected`）并由客户端自动重连 [driver.go:88-97]——连接的 `IsConnected()`
读取实时状态。

### 2.2 一次发布，逐层走读

`pub.Publish(ctx, msg)` [messaging.go]：

1. 信封 → `nats.Msg{Subject, Data, Header}`；`messaging.Message.Key` 经保留 header
   `x-msg-key` 透传（消费侧还原进 `Key`，不泄漏进 `Headers`）。空 header map → nil header。
2. 压测标记：`prop.Inject(ctx, …)` 写入 `X-Traffic: loadtest`；非压测流量下是空操作。
3. driver 声明发布的语义并经连接的受治理链（`chain.Run`）执行：executor 打开 producer
   span（挂在调用方活动 span 下）、从 attempt ctx 注入 W3C `traceparent` 到 `nm.Header`、
   记录调用/尝试时长并写 access log。
4. 裸 `conn.PublishMsg`（异步缓冲写——broker 确认前即返回；需确认用 Flush，
   见 [nats.go 文档](https://docs.nats.io/)）。executor 包裹的正是这次线上调用，恰好计一次。

### 2.3 一次消费，逐层走读

`sub.Subscribe(handler)` [messaging.go]：handler 先包 `messaging.Recover`（panic → error
路径，不冲垮 SDK goroutine）；driver 经连接内部的消费缝订阅（group 为空即普通订阅，
非空即 queue group / 竞争消费）。每条消息：

1. 从信封 headers 提取上游 W3C `traceparent` 到新 ctx，声明消费语义，再送入连接的入站句柄
   （observe → admission → fault → handler）：打开 consumer span（producer span 的子）、
   记录时长并写 access log。
2. `X-Traffic` header 重新物化进 ctx 作为压测标记。
3. `fromNatsMsg` 将多值 header 压平为首值。

core NATS 投递是 at-most-once 且 fire-and-forget：没有 ack/nack/重投，所以入站句柄上的治理拒绝
只能丢消息。当前就是这样处理的：丢弃时打 Warn 并带上拒绝裁决，而不是报成 handler 失败。

### 2.4 哪些受保护、哪些不受

消息 Driver 是唯一受治理、被观测的路径：

- **发布**走出站链（observe → 限流/熔断 → 放火）；
- **消费**走入站句柄（observe → admission → 放火 → handler）；拒绝会丢消息并记日志（见 §2.3）。

原生 `*nats.Conn` 是包私有的：Publisher 与 Consumer 是仅有的入口，应用里不存在绕过链路的
通道。限流/熔断状态按连接（`nats:<url>`）聚合，同一连接上的所有 subject 共享。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.messaging.<name>.*`。每个条目是一个实例，`backend` 值选择实现。分组 key `tls` 绑定嵌套共享 struct——
其子 key 属于 security，不属于本 starter。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `backend` | string | — | **必填**；必须为 `nats`，用于选择实现。 | — |
| `driver` | string | `?` | Driver bean 名。`?` 表示存在时按类型注入（公司 `Driver` 或内置 `DefaultDriver`）；写名字则注入该 bean，不存在则启动失败。 | bean 名未知 → 启动报错。 |
| `url` | string | — | **必填**（`expr:"$ != ''"` [config.go:31]）；逗号分隔多服务器交给 `nats.Connect`。 | 缺失/空 → 启动期绑定错误。 |
| `name` | string | "" | 服务端连接名（不是治理 label 的组成部分，label 固定为 `nats:<url>`）[driver.go:77]。 | 空名可用。 |
| `username` / `password` | string | "" | 都设置 → `nats.UserInfo`。与其他认证风格正交 [driver.go:103-105]。 | 只设 username → 发送空密码。 |
| `token` | string | "" | → `nats.Token` [driver.go:106-108]。 | 与 username 并用 → nats option 后者覆盖（NATS 定义）。 |
| `creds-file` | string | "" | JWT+nkey seed 文件 → `nats.UserCredentials` [driver.go:109-111]。 | 路径错误 → 启动失败。 |
| `nkey-file` | string | "" | nkey seed → `nats.NkeyOptionFromSeed`；加载失败带解释并中断启动 [driver.go:112-118]。 | 坏 seed → 启动报错。 |
| `tls` | group | 关 | `tls.enabled=true` → `security.BuildClient()` → `nats.Secure`；BuildClient()==nil → 裸 `nats.Secure()` [driver.go:119-131]。⚠ 用 `BuildClient()` 而非 `BuildServer()`——与其他 client starter 同样的 client-TLS 姿态。子 key：`enabled`/`ca-file`/`cert-file`/`key-file`/`insecure-skip-verify`/`server-name`（security 的 tag）。 | TLS 不匹配 → 启动期连接错误。 |
| `max-reconnects` | int | 60 | → `nats.MaxReconnects`；-1 = 无限 [driver.go:78]。 | -1 且 broker 宕机 → 永久重连循环（设计如此）。 |
| `reconnect-wait` | duration | 2s | 重连尝试间隔 [driver.go:79]。 | 过小 → 对宕机集群高频重连。 |
| `connect-timeout` | duration | 5s | 仅约束**首次拨号** [driver.go:80]。 | 过小 → 慢网络误判启动失败。 |
| `ping` | bool | false | 可选启动探测：单次检查裸 client 的 `IsConnected()`，broker 不可达则启动失败；默认关，未就绪的 broker 到首次发布才暴露 [driver.go:197-202]。 | 期待 fail-fast 却没开 → 启动"成功"，首次发布失败。 |
| `governance.timeout` | duration | `""` | **发布/请求**的静态调用超时，仅在没有推送规则时使用。嵌套在 `governance` 下，因为上面的 `connect-timeout` 是 NATS 拨号选项。 | — |
| `governance.connect-timeout` | duration | `""` | 发布/请求的静态建连预算（每次尝试）。 | — |
| `governance.retry.*` | block | 无 | 发布/请求的静态重试计划。不配 = 恰好一次：发布会造成二次消息。 | 配置它会重复投递。 |

发布走出站链（observe → 限流/熔断 → 放火）。消费走入站句柄（observe → admission → 放火 → handler）：投递是 at-most-once，无 ack/nack，拒绝意味着丢消息（Warn 日志）。

grep 核对：本 starter Go 文件中 14 个去重 `value:` tag 恰为 `url`、`name`、`username`、
`password`、`token`、`creds-file`、`nkey-file`、`tls`、`max-reconnects`、
`reconnect-wait`、`connect-timeout`
（即 `${enabled:=false}`）、`ping`，以及可选的 `driver` 选择器——全部在表内；两边无多余项。

---

## 4. 验证与故障演练

### 4.1 broker 宕机快速失败

```bash
docker stop nats
go run .          # 启动中断："failed to connect nats: nats://127.0.0.1:4222"
```

启动后演练：`docker stop nats` → Warn `nats disconnected`，应用存活，
`IsConnected()` 报告 false；恢复 broker → Info `nats reconnected to ...` [driver.go:88-97]。

### 4.2 guarded 路径

治理开启且限流收紧（§1 governance.yaml）时：

- 热循环里调 `pub.Publish(ctx, msg)` → burst 耗尽后以
  `resilience.ErrRateLimited` 拒绝，且被拒调用不会触达 socket
  [resilience_test.go:53-65]。
- 熔断演练：让发布持续失败（启动后停 broker）直到 `error-threshold` 跳闸 → 后续
  guarded 调用返回 `ErrCircuitOpen`，不执行发布 [resilience_test.go:69-84]。

### 4.3 治理标签核对

executor 的 service 是 `nats:<url>` [client.go:89]。把 governance.yaml 规则限定到
`nats:orders-service`（或前缀），策略即精确落到该连接。验证：wrapped-executor
的拒绝会发 span + counter（`system="nats"`，由 resilience-observe 桥命名）
[publisher.go:179-181]——演练后去 trace/metric 里 grep `nats`。

### 4.4 消息往返与 driver 映射存活

发布带 `Payload` + `Headers{"tenant":"acme"}` 的信封；消费侧断言：

- `m.Payload` 逐字节存活。
- `m.Headers["tenant"]` 存活（string→nats.Header→string）。
- tracing 生效时 `m.Headers["traceparent"]` 存在（§2.2 第 4 步注入）。
- `m.Key` 经保留 header `x-msg-key` 往返（`m.Headers` 中不可见）。
- 多值 header：仅首值存活。

### 4.5 指标 / span / 日志读取

- access log：每次声明的发布/消费一条结构化记录，由 resilience 发射器写在 `nats`/`access`
  tag 下（默认 `brief`；`detailed` 追加至多 `maxArgBytes` 的 payload 字节）。失败 → Warn；
  带 subject 的成功 → Debug；无 subject 的成功 → Info。
- metrics：`messaging.client.operation.duration`（调用级）与
  `messaging.client.attempt.duration`（尝试级）histogram，加
  `messaging.client.active_requests` gauge，标签为 `messaging.system="nats"`、
  `messaging.operation`、`status`——subject 只作为 span/log 细节、永不进标签；
  `resilience.client.calls` 每次调用计数。`curl -s :9370/metrics | grep -i nats`。
- span：每次发布/消费一个 span，名为 `publish` / `consume`，携带
  `messaging.system` / `messaging.operation` / `messaging.destination.name`，经 W3C header
  关联；[example-otel/](example-otel/) 附带完整
  Jaeger 校验（`http://127.0.0.1:16686/api/traces?service=...`）。
- 连接事件：`messaging.client.connection.state_changes` counter（留在 starter，由 NATS
  客户端自身回调驱动）以及 async error / disconnect / reconnect / close 落在日志 tag
  `app_def` [driver.go:81-102]。
- 停机：Drain 让在途订阅收尾；`exec.Close()` 的错误在 Drain 之后返回给
  destroy 钩子 [client.go:105-113]。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 启动中断 `failed to connect nats` | broker 宕机 / `url` 错 / 认证被拒（首次拨号快速失败）[driver.go:132-136] | 启动 broker（`docker run ... nats:2.10 -js`），修 `url`/认证。 |
| guarded 调用突然报哨兵错误 | 限流耗尽或熔断打开——设计行为 [publisher.go:187-192] | 检查 governance.yaml 策略；熔断冷却后自愈。 |
| 第二个 header 值丢失 | driver 多值 header 压平取首值（单值信封） | 额外值放 payload。 |
| 日志出现重连风暴 | 集群宕机时 `reconnect-wait` 过小 | 调大；重连本就是客户端的可靠性机制。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key | 14 个 starter 本地 value tag（+ tls 分组子 key 在 security） |
| 必填 | 1（`url`） |
| quickstart 前置外部依赖 | 1（nats；collector 可选用于可观测） |
| "注意/坑"条数 | 4 |

设计嫌疑（审计台账）：

- **消息 Driver 是唯一受治理/被观测的路径**；原生连接包私有，不存在未治理入口。
- **未解**：多值 header 压平取首值；core NATS 无 ack/nack，消费侧 admission 拒绝只能丢消息（日志可见）。
