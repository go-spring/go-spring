# starter-rocketmq 使用说明 — 参考手册

详细使用参考。概览见 [README.md](README.md)。所有行为声明均与 starter 源码
（`starter.go`、`config.go`、`publisher.go`、`consumer.go`、`messaging.go`、
`driver.go`）及可运行的
[example/](example/) / [example-otel/](example-otel/) 核对——文中方括号为 file:line 锚点。
**RocketMQ 语义（topic、消费组、tag、重试、clustering/broadcasting）见
[rocketmq-client-go 官方文档](https://github.com/apache/rocketmq-client-go) 与
[RocketMQ 官方文档](https://rocketmq.apache.org/docs/)**——本文只写 go-spring 的增量。
客户端库为 `github.com/apache/rocketmq-client-go/v2`（remoting 客户端，非 5.x gRPC 的
`rocketmq-clients`）。

**激活条件**：出现任意 `spring.messaging.publisher` / `spring.messaging.consumer` 配置
（每个方向一个 `OnProperty` 模块 [starter.go:45,63]）。每个 `backend=rocketmq` 的条目
产出一个以其名字命名的 bean——出站条目是 `messaging.Publisher`，入站条目是消费
`gs.Server`；其底下的原生 producer / push consumer 由该 bean 持有。

---

## 1. 完整工程示例

一个经 driver（broker 中立信封）收发的服务，附裸 SDK 逃生口、actuator 与 OTel。文件树：

```
demo/
├── go.mod
├── main.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖）：

```
require (
    github.com/apache/rocketmq-client-go/v2 v2.1.2
    go-spring.org/spring             v1.3.x
    go-spring.org/starter-rocketmq   latest
    go-spring.org/starter-actuator   latest   // 可选：/metrics 挂载
    go-spring.org/starter-otel       latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** —— 业务消息走 driver，一次关键发送走 guarded 裸路径：

```go
package service

import (
    "context"

    "go-spring.org/cloud/messaging"
    "go-spring.org/log"
    "go-spring.org/spring/gs"
)

// Handler 是唯一的 messaging.Handler bean：每个 consumer 实例把消息投给它，
// 并带上消息来自的 topic。
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    log.Info(ctx, "order received", log.String("topic", topic), log.String("key", m.Key))
    return nil // nil = ConsumeSuccess；error = ConsumeRetryLater（broker 重投）
}

func init() { gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]()) }

// Service 通过名为 "b" 的 messaging.Publisher bean 发布。
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func init() {
    gs.Provide(func(s *Service) (gs.Runner, error) {
        return func(ctx context.Context) {
            err := s.Pub.Publish(ctx, "hello", &messaging.Message{
                Key:     "order-42",
                Payload: []byte(`{"id":42}`),
                Headers: map[string]string{"from": "demo"},
            })
            if err != nil {
                log.Error(ctx, log.TagAppDef, err, "publish failed")
            }
        }, nil
    })
}
```

**conf/app.properties**：

```properties
# --- 出站：publisher bean "b" ----------------------------------------------
spring.messaging.publisher.b.backend=rocketmq
spring.messaging.publisher.b.name-servers=127.0.0.1:9876
spring.messaging.publisher.b.ping=true          # 启动期对 name server 做 TCP 探测

# --- 入站：consumer bean "a" -----------------------------------------------
spring.messaging.consumer.a.backend=rocketmq
spring.messaging.consumer.a.name-servers=127.0.0.1:9876
spring.messaging.consumer.a.group=order-workers
spring.messaging.consumer.a.topics=hello

# spring.messaging.publisher.b.access-key=...     # ACL：必须与 secret-key 成对
# spring.messaging.publisher.b.secret-key=...

# --- actuator + otel -------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=9464

# --- governance（rocketmq:127.0.0.1:9876 的限流/熔断）---------------------
# (the file source is wired in source.go; no property key)
```

**启动 RocketMQ**（复制 [example/docker-compose.yml](example/docker-compose.yml) 与
[example/broker.conf](example/broker.conf)；`brokerIP1=127.0.0.1` + `listenPort=10911`
的广播地址组合与 `autoCreateTopicEnable=true` 对宿主机侧客户端很关键）：

```bash
docker compose -p gs-rocketmq-demo up -d        # namesrv :9876 + broker :10911
docker exec rmqbroker sh mqadmin updateTopic -n namesrv:9876 -c DefaultCluster -t hello
go run .
```

⚠ push consumer 的 Subscribe 会立刻查询 topic 路由信息，topic 不存在即失败；而
`autoCreateTopicEnable` 只在首次**生产**时生效——应用启动前必须先建 topic（这也是
[example/check.sh](example/check.sh) 以 `mqadmin topicList` 可见性做门禁的原因）。

**验证**：

```bash
grep _app_rocketmq_access app.log | tail -2   # driver publish/consume 记录
curl -s :9464/metrics | grep messaging.client # 声明式操作指标（调用级 + 尝试级）
curl -s :9370/healthz
```

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-rocketmq
  └─ gs.Module(OnProperty("spring.messaging.publisher|consumer"))：每个方向一个模块
        └─ conf.BindByBackend("${spring.messaging.publisher|consumer}", "rocketmq")
             → 每个 <name> 条目一份 PublisherConfig / ConsumerConfig        [starter.go:45-78]
              └─ Provide(newPublisher|newConsumer).Name(<name>)
                   .Destroy((*Publisher).Close) / gs.Server Stop           [starter.go]

gs.Run()
  ├─ 构造 newPublisher / newConsumer：
  │    1. Driver.CreateProducer / CreatePushConsumer —— 可选的 Driver bean（由
  │       ${...driver} 按实例选择：未设置 = 按类型注入，配置 = 按 bean 名注入，
  │       指定的 bean 不存在则启动失败），未提供时用内置（OnMissingBean）DefaultDriver：
  │       成对校验 access-key/secret-key（单边 → 启动失败）、跑可选的 Ping 探测
  │       （TCP dial，首个可达地址即通过，每地址 3s 预算），返回 SDK 对象：
  │       producer 已 Start，push consumer 已建但未启动。                 [driver.go]
  │    2. 方向 bean 挂自己的头：publisher 把 producer 包进治理 executor
  │       （ExecutorFor，来自注入的 *governance.Runtime）；consumer 用同一
  │       service label 建入站句柄。
  ├─ SIGTERM → Publisher.Close = 链 Release(true) → producer.Shutdown()；
  │  Consumer.Stop → push consumer.Shutdown()                        [publisher.go, consumer.go]
```

源码核对要点：

- 探测是 TCP dial，**不是** broker 往返——能抓地址写错，抓不到 ACL/凭证错误
  （探测循环首个成功即返回）。
- producer 与 push consumer 都归各自的方向 bean 持有；不存在共享的包装注册表，
  也就没有需要防御的 Close 竞争。
- push consumer 在 `Run` 中订阅全部配置的 topic，等应用就绪信号后才 Start。
- **没有 health.Indicator**（家族统一决策；见 README 的健康检查一节）。

### 2.2 守护机制 —— 精确包裹顺序与未守护范围

由 Publisher 挂载的 resilience executor 只经**唯一接缝**驱动，且每次调用在进入前先**声明**
自己的操作——starter 声明，resilience 层发射：

```
GovernedProducer.SendSync(ctx, msg)                       [publisher.go]
  ├─ operation("send", msg.Topic) — 声明方向（span 名）、messaging.system/operation
  │     标签、作为 Detail（绝不进 label）的 topic，以及操作的 Service
  │     （治理规则匹配的身份）
  └─ chain.Run(ctx, g.exec, op, send)                     [publisher.go]
       — 最外层 observe，内部 resilience（限流/熔断），最内层 fault；
         picker 为 nil，RocketMQ 自己寻址。观察器依据声明发射 span +
         messaging.client.* 指标 + 访问日志；拒绝时返回 resilience 哨兵，
         发送不落到线上。
```

consume 方向则把每条投递的消息送入**入站句柄**：observe → admission（限流/并发/放火）→
handler [messaging.go]。

`center.ExecutorFor("rocketmq", service)` 内的包裹顺序 [cloud/governance/runtime.go]，
由方向 bean 挂载时调用：`mgr.ExecutorFor("rocketmq", service)`——mgr 为注入的
`*resilience.Manager`——返回已完整组装的 executor（核心 breaker/limiter/retry 被 resilience
观察器包住——outcome 计数器 + 访问日志）→ 最外层再由 `inj.WrapClientExecutor(...)`
包裹（来自注入的 `*clientfault.Manager` 的运行时故障注入；注入的错误会穿过内层重试循环，因此
breaker 会计入它）。`*resilience.Manager` 必填——容器始终提供；
不存在 unmanaged/仅观测的兜底。

- driver 的 `Publish` 走出站链、consume 走入站句柄，两者都受治理。**未治理、未观测**：直接
  调用裸 SDK 客户端（`SendSync`、`SendAsync`、裸 push consumer）。不再有手动 span 辅助函数——
  原生 client 就是逃生口。
- 服务标签为 `rocketmq:<name-servers>`——逗号拼接的 `name-servers` 列表，与 kafka
  starter 同一约定；两个指向同一 name-server 集群的配置条目共享同一个治理服务
  （`name-servers` 段永远不会出现在标签里，见 §6）。
- governance 关闭时 `mgr.ExecutorFor` 返回透明直通，driver 的 publish 与裸 `SendSync` 行为
  完全一致（TestGovernedProducerRunsThroughExecutor 证明）。
- 拒绝（限流/熔断开启）返回 resilience 哨兵错误，**发送不会被调用**（
  TestGovernedProducerRejectionSkipsSend 证明）。

### 2.3 一次 publish 逐层走读（driver 路径）

`pub.Publish(ctx, &messaging.Message{Key, Payload, Headers})` [messaging.go]：

1. 为 publisher 的固定 topic 构建 `primitive.Message`；`Key`（单个字符串）经 `WithKeys`
   成为消息 key；每个 Header 写入 user property。
2. 若 ctx 携带压测标记，写入 `x-traffic=loadtest` user property [traffic.go:60]。
3. governed producer 声明该 publish（`operation("send", msg.Topic)`）并经 `chain.Run` 执行：
   方向即 span 名，`messaging.system`/`messaging.operation` 是有界的 label，topic 则是
   逐调用 Detail——只到 span 与日志、绝不进 label。
4. `producer.SendSync(attemptCtx, msg)`——同步阻塞至 broker ack；W3C trace 上下文从
   attempt ctx 注入消息 user properties，因此 traceparent 携带的是 executor 的 span。
5. resilience 观察器（唯一发射点）把结果记到 `messaging.client.operation.duration`
   （调用级）、`messaging.client.attempt.duration`（每次重试）与
   `messaging.client.active_requests`，并写一条访问日志（`_app_rocketmq_access`）。

### 2.4 一次 consume 逐层走读（driver 路径）

SDK push-consumer 协程回调 starter 的 handler [messaging.go]：

1. Subscribe 时已用 `messaging.Recover` 预包裹：handler panic 转为普通错误
   （nack/重投），不会 unwind 进 SDK 协程。
2. 每条消息：driver 从 user properties 提取上游 W3C trace（`extractTraceContext`），在 handler
   ctx 上声明该 consume（`operation("consume", topic)`），再经消费者的入站句柄
   （`Consumer.inb`）运行：observe → admission → handler——consumer span、指标与访问日志来自
   声明，治理拒绝不会到达 handler。
3. `x-traffic` property 映射回 ctx，handler 里 `traffic.IsLoadTest(ctx, prop)` 为真。
4. `fromMessageExt` 构建信封：`Key` 取 KEYS property、`Payload` = body、
   `Headers` = **全部** user properties、`Timestamp` 取 StoreTimestamp [messaging.go]。
5. handler 出错 → Error 日志 + `ConsumeRetryLater`（broker 按 RocketMQ 重试语义重投）；
   治理**拒绝** → Warn 日志 + `ConsumeRetryLater` 且不返回错误，避免把忙碌实例误报为毒消息；
   成功 → `ConsumeSuccess` [messaging.go]。

已知映射丢失（双向）——均在 messaging.go 核对：

| 字段 | Publish（信封 → RocketMQ） | Consume（RocketMQ → 信封） |
|---|---|---|
| Key | 单字符串 → 单个消息 key | KEYS property 读回为一个字符串；多 key 生产方得到拼接值而非原列表 |
| Headers | 条目原样写入 user properties | 返回**全部** properties，含 SDK 内部项（`traceparent`、KEYS、`x-traffic`）——会漏进 `msg.Headers` |
| Tags | **无映射**——`messaging.Message` 无 tag 概念；driver 发的是无 tag 消息 | **无映射**——订阅硬编码选择器 `TAG *`；按 tag 过滤消费需走裸客户端 |
| Timestamp | 不发送 | StoreTimestamp（broker 存储时间），非 BornTimestamp |
| Topic | 在 NewPublisher 时固定 | 不回填到信封 |

能干净存活的双向字段：Payload、自定义 Headers、Key（单个）、trace context——正是
[example/main.go] 断言、TestFromMessageExt 覆盖的内容 [rocketmq_test.go:102-117]。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.messaging.<name>.` 下（经 `conf.BindByBackend` 的实例前缀绑定，不是
绝对属性的 Pool 规则）。starter 内 8 个 value tag（含 `driver`）——已与 grep
结果比对，两边均无多余项。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `backend` | string | — | **必填**；必须为 `rocketmq`，用于选择实现。 | — |
| `name-servers` | []string | — | **必填**（`expr:"len($) > 0"` [config.go:35]）。NameServer 地址列表；同时供 ping 探测使用。 | 缺失/为空 → 绑定期校验错误。 |
| `instance-name` | string | `""` | 区分同主机多客户端。留空安全：SDK 会把 "DEFAULT" 改写为每个 producer/consumer 唯一名（见 README 的设计说明）。设置后 remoting 客户端共享一个连接池。 | 多余的显式值 → 想隔离时却共享了池。 |
| `access-key` | string | `""` | ACL access key。⚠ 必须与 `secret-key` 成对——单边启动即失败，错误信息带客户端名 [starter.go:60-62]。 | 单边 → 启动错误；值错误 → 首次收发失败（探测只到 TCP 层）。 |
| `secret-key` | string | `""` | 与 access-key 配对的 ACL secret key [config.go:48]。 | 同上。 |
| `ping` | bool | `false` | 可选：bean 创建期对 name server 列表 TCP dial；首个可达地址即通过，每地址 3s [driver.go:146-160]。 | true → 地址错误中止启动；false → 延迟到首次使用才暴露。 |
| `ping-timeout` | duration | `1500ms` | `ping` 启动探测的预算：一次拨号 + TLS 握手 + 鉴权 + 一个最简请求。只在握手确实慢时调大；服务端没起来应该关 `ping`，而不是拉长等待。 | 太小 → 握手慢的后端启动失败；太大 → 后端宕机时启动缓慢。 |
| `timeout` | duration | `""` | **发布**的静态调用超时，仅在没有推送治理规则时使用。 | — |
| `connect-timeout` | duration | `""` | 发布的静态建连预算（每次尝试）。 | — |
| `retry.*` | block | 无 | 发布的静态重试计划（`max-retries`、`initial-interval`、`multiplier`、`max-interval`、`randomization-factor`、`retry-budget`）。不配 = 恰好一次：发布会造成二次消息。 | 配置它会重复投递。 |

治理在两侧生效：**发布**走出站链（observe → 限流/熔断 → 放火）；每条**投递的消息**走入站路径（observe → admission：限流/并发/放火 → handler）。被拒绝的投递会请求 RocketMQ 稍后重投（`ConsumeRetryLater`），不会被当作毒消息上报。

---

## 4. 验证与故障演练

### 4.1 含 driver 字段存活的消息往返

运行 [example/check.sh](example/check.sh)（compose 带 `-p` 隔离、topic 创建、成功标记门禁
——各门禁存在的原因见脚本注释），或手动：

```bash
go run .                                  # 期望输出 "Response from server: value"
```

example 断言 Payload 与自定义 Headers 往返存活 [example/main.go:110-120]。要自行断言
Key 存活，可在 handler 里打印 `msg.Key`——应得到同一个字符串。

### 4.2 broker 宕机 ping 探测

```properties
spring.messaging.a.backend=rocketmq

spring.messaging.a.name-servers=127.0.0.1:19876   # 无监听
spring.messaging.a.ping=true                      # 显式开启启动探测
```

`ping=true` 时启动失败并报 "rocketmq name server probe failed on ..." [starter.go:74-79]；
默认 `ping=false` 下同样配置可正常启动，首次使用才失败。注意探测只证明可达性——
TCP 可达但 ACL 错误照样能启动。

### 4.3 guarded 与 unguarded 对比

对服务 `rocketmq:127.0.0.1:9876` 配 governance 限流策略（标签 = `rocketmq:` + 逗号拼接的
name-servers——须与 governance 规则一致）：

- 压 driver 的 `Publish`（唯一受治理的发送路径）→ 拒绝返回
  `resilience.ErrRateLimited`，发送未被调用，出现 `resilience.error_type=rate_limited` 的
  `resilience.client.calls` 记录，以及每次调用一条访问日志（`_app_rocketmq_access`，
  回退路径为 `_app_resilience`）[cloud/governance/dataplane/outbound/resilience/observe.go]。
- 直接在 producer 上调用裸 `SendSync` 则未守护（§2.2）：它是应用自己的路径、外面没有
  executor。这个对比正是 §2.2 的边界。

### 4.4 governance 标签核对

```bash
curl -s :9464/metrics | grep resilience_calls
# resilience.service / service 标签必须是 "rocketmq:127.0.0.1:9876"——
# name server 列表，而非配置条目名（§2.2）
```

### 4.5 metrics / span / 日志读取

- driver 路径（声明式操作，由 resilience 层发射）：span 名为 `publish` / `consume`，
  直方图 `messaging.client.operation.duration`（调用级，单位 s）、
  `messaging.client.attempt.duration`（尝试级，每次重试一条）与 up-down 计数器
  `messaging.client.active_requests`；属性 `messaging.system=rocketmq`、
  `messaging.operation=publish|consume`，另有 `status` 与作为 span/日志 Detail 的 topic。
  `resilience.client.calls` 计数器始终计数该调用。访问日志 tag `_app_rocketmq_access`：
  字段 `messaging.operation`、`messaging.destination.name`（截断至 512）、`status`、
  `duration_ms`；带 topic 的成功在 Debug、出错在 Warn。
- guarded 路径（未声明的回退）：直方图 `resilience.client.duration` 与计数器
  `resilience.client.calls`（带完备的 `resilience.error_type`），日志 tag
  `_app_resilience`。
- 手动 helper（裸客户端）：tracer `go-spring.org/starter-rocketmq` 产出 span
  `rocketmq.produce` / `rocketmq.consume <topic>`，属性 `messaging.system/
  destination.name/operation` [publisher.go]；W3C context 经 `msgCarrier` 随
  user properties 传播（往返由 TestMsgCarrierRoundTrip 证明 [rocketmq_test.go:74-98]）。
  [example-otel](example-otel/main.go) 验证关联 span 落入 Jaeger（`:16686`，服务名
  `rocketmq-otel-example`）。
- 压测标记演练：在带流量层标记的 ctx 下 publish；consumer handler 里
  `traffic.IsLoadTest(ctx, prop)` 经 `x-traffic` property 变为真 [messaging.go]。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 启动失败 "name server probe failed" | `name-servers` 错误/不可达 | 修正列表；探测按每地址 3s 预算逐个 dial [driver.go:149]。 |
| 启动失败 "access-key and secret-key must be set together" | ACL 单边配置 [starter.go:60] | 成对设置或都留空。 |
| 建完 topic 立刻 Subscribe 失败 | 路由尚未在 name server 可见（心跳滞后，最长 60s） | 应用启动前以 `mqadmin topicList -n namesrv:9876` 做门禁（见 check.sh）；example-otel 先用 SDK admin API 建 topic。 |
| consumer 静默收不到消息 | Subscribe 时 topic 不存在，或消费组不对 | 提前建 topic；记住消费组是 competing-consumers 单元。 |
| 裸 `SendSync` 毫无 resilience 效果 | 裸发送路径未受守护，只有 messaging Driver 受守护 | 受保护的发送请走 Driver（§2.2）。 |
| 一切正常但没有 trace | 未 import starter-otel | 所有 OTel helper 无它是静默 no-op [publisher.go:46-48]。 |
| 看不到 SDK 连接/rebalance 日志 | starter 不接管 rlog，SDK 日志留在它自己的 logger | 看 stderr，并在启动前设置 `ROCKETMQ_GO_LOG_LEVEL`（默认 `Info`）。 |
| consumer 不停重投 | handler 持续返回 error → ConsumeRetryLater | 修 handler；driver 无 DLQ 接线——需要时用裸客户端配合 RocketMQ 重试/DLQ 语义。 |
| 重新部署后重复消费 | 同组 rebalancing；信封时间戳基于 StoreTimestamp | RocketMQ clustering 的预期行为；见官方消费组文档。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 7（全部在 Config） |
| 其中必填 | 1（`name-servers`） |
| quickstart 前置外部依赖 | 2（namesrv + broker，同一 compose） |
| "注意/坑"条数 | 6 |

设计嫌疑（审计台账；除注明外均承接自上一版）：

- 无 TLS 配置面，尽管 SDK 支持（承接，未修）。
- driver Subscribe 硬编码 `TAG *` 选择器；不支持 tag 子表达式，且
  `messaging.Message` 根本无法携带 tag（§2.4 表）（承接，未修）。
- driver Timestamp 用 StoreTimestamp 而非出生时间（承接，未修）。
- 消费信封把 SDK 内部 user properties（`traceparent`、KEYS、`x-traffic`）漏进
  `Headers`，多 key 往返返回拼接字符串（§2.4；新增）。
- 服务标签的 name-servers 段是死代码——`ResourceLabel` 在客户端名处即返回，
  传入的地址列表永远不可能出现在标签里（§2.2；新增；上一版文档的
  `rocketmq|<name>|<name-servers>` 标签说法有误，本文已更正）。
- messaging Driver 是唯一受治理/被观测的路径：发布走出站链、消费走入站句柄；
  直接调用裸 SDK 按设计既不受治理也不被观测（§2.2、§2.3、§2.4）。
