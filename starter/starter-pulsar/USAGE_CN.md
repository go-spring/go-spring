# starter-pulsar 使用说明 — 参考手册

详细使用参考。概览见 [README.md](README.md)。所有行为声明均与 starter 源码
（`config.go`、`starter.go`、`publisher.go`、`consumer.go`、`driver.go`）及可运行的
[example/](example/) / [example-otel/](example-otel/) 核对，括号内为 file:line 抽查点。
**Pulsar 自身语义（订阅、消息 key、properties、保留/重投）见
[Pulsar 官方文档](https://pulsar.apache.org/docs/next/client-libraries-go/)** —— 下文只写
go-spring 的增量。

**激活条件**：出现任意 `spring.messaging` 配置 —— 模块注册于
`gs.OnProperty("spring.messaging")`（前缀匹配）[starter.go:38]。每个条目是一个实例，`backend` 值选择实现。设计上
没有包装类型：pulsar 除了 client 本身没有值得包裹的实体，治理状态由各方向 bean 自持。

---

## 1. 完整工程示例

一个经 messaging.Driver 同时做生产与消费的服务，含原生指标、OTel tracing 与治理。
文件树：

```
demo/
├── go.mod
├── main.go
├── messaging.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖）：

```
require (
    github.com/apache/pulsar-client-go latest
    go-spring.org/spring               v1.3.x
    go-spring.org/starter-pulsar       latest
    go-spring.org/starter-actuator     latest   // 可选：readiness + OTel 指标挂载
    go-spring.org/starter-otel         latest   // 可选：真实 trace 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "demo/messaging"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-pulsar"
)

func main() { gs.Run() }
```

**messaging.go** —— driver 发布 + 消费，以及受治理保护的裸路径：

```go
package messaging

import (
    "context"

    "github.com/apache/pulsar-client-go/pulsar"
    "go-spring.org/cloud/messaging"
    "go-spring.org/spring/gs"
    StarterPulsar "go-spring.org/starter-pulsar"
)

func init() {
    // 把注入的裸 client 适配为 broker 无关的 Driver。gs.TagArg("main")
    // 取 spring.messaging.main 实例；driver bean 此处未命名。
    gs.Provide(StarterPulsar.NewDriver, gs.TagArg("main"))

    gs.Provide(func(b messaging.Driver) (gs.Rooter, error) {
        // Publisher：driver 为 topic 惰性创建一个 producer。
        pub, err := b.NewPublisher(context.Background(), "persistent://public/demo/orders")
        if err != nil {
            return nil, err
        }
        // Subscriber："orders-group" 即 Pulsar Shared 订阅名。
        sub, err := b.NewSubscriber(context.Background(),
            "persistent://public/demo/orders", "orders-group")
        if err != nil {
            return nil, err
        }
        // handler 出错 → Nack → Pulsar 重投 [driver.go:147-151]。
        err = sub.Subscribe(context.Background(), func(ctx context.Context, m *messaging.Message) error {
            return process(ctx, m) // Key/Payload/Headers/Timestamp 均在往返中保留
        })
        if err != nil {
            return nil, err
        }

        return func(ctx context.Context) error {
            // driver 发布：driver 声明该次发布（topic/方向）并在 resilience executor 下执行，
            // 由 resilience 层发射 span、messaging.client.* 指标与访问日志，并把 W3C trace
            // 上下文注入消息 properties [messaging.go]。
            return pub.Publish(ctx, &messaging.Message{
                Key:     "user-42",                    // 成为 Pulsar 消息 key
                Payload: []byte(`{"amt":100}`),
                Headers: map[string]string{"trace-ctx": "biz"}, // 成为 Properties
            })
        }, nil
    })
}

**conf/app.properties** —— 上述用到的完整配置面：

```properties
spring.messaging.main.backend=pulsar

# --- pulsar client（实例 "main"）---------------------------------------------
spring.messaging.main.url=pulsar://127.0.0.1:6650
spring.messaging.main.ping=true
# 对未分区 topic 的 lookup 即使 topic 不存在也会成功，
# 因此普通 topic 在全新 standalone 集群上是安全的探测目标。
spring.messaging.main.health-check-topic=persistent://public/demo/orders
spring.messaging.main.operation-timeout=30s
spring.messaging.main.connection-timeout=5s

# --- actuator + otel ----------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0        # OTel 指标仅经 actuator 暴露

# --- 治理（服务 pulsar|pulsar://127.0.0.1:6650 的熔断/限流）-------------------
# (the file source is wired in source.go; no property key)
```

**启动 Pulsar**（同 [example/docker-compose.yml](example/docker-compose.yml)）：

```bash
docker run -d --name pulsar -p 127.0.0.1:6650:6650 -p 127.0.0.1:8080:8080 \
    apachepulsar/pulsar:3.2.0 bin/pulsar standalone
# 就绪闸门（6650 端口开放远早于 broker 可用 —— example/check.sh:36-44）：
for i in $(seq 1 60); do curl -fsS http://127.0.0.1:8080/admin/v2/brokers/health \
    | grep -qi ok && break; sleep 1; done
```

**验证**：

```bash
go run .                                   # broker 不可达时 ping 探测中止启动
curl -s :9091/metrics | grep pulsar_client_ # 原生 client 指标
curl -s :9370/metrics | grep messaging.client # 声明式操作指标（调用级 + 尝试级）
grep -E '_app_pulsar|pulsar' app.log        # driver + client 日志行（tag _app_def）
```

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-pulsar
  └─ gs.Module(OnProperty("spring.messaging")) 在任意 spring.messaging.* key 存在时触发
        └─ conf.BindByBackend("${spring.messaging}", "pulsar") → 每个 <name> 条目一份 Config     [starter.go:38-46]
              └─ Provide(newClient, IndexArg name+config, IndexArg 3,?Driver).Name(<name>)
                   .Destroy(destroyClient)

gs.Run()
  ├─ ctor newClient [starter.go:89]：
  │    1. 可选 Driver bean —— 无则注册内置 DefaultDriver（OnMissingBean）  [starter.go]
  │    2. d.CreateClient(ctx, name, c, center)：
  │       ClientOptions、认证（mTLS>token 文件>token）、TLS、pulsar.NewClient，
  │       随后 Ping 探测：cl.TopicPartitions(HealthCheckTopic) —— 一次覆盖
  │       地址+认证+TLS 的 lookup（不产生消息）；失败 → cl.Close + 启动报错
  │    3. 方向 bean 自持状态：publisher 持有 executor + service label，
  │       consumer 持有入站 handle
  ├─ 就绪：无 health indicator —— 探测只在启动期生效
  └─ SIGTERM → Publisher.Close 释放自己的 producer 再 cl.Close()；
       Consumer.Stop 取消并排空接收循环、关闭自己的 consumer 再 cl.Close()
```

**装配扩展点**：连接装配由 `Driver`（接口，`driver.go`）负责：
`CreateClient(ctx, name string, c ConnConfig, center *governance.Runtime) (pulsar.Client, error)`。
driver 只负责拨号与启动探测，返回原始 `pulsar.Client`；治理（出站 executor / 入站 handle）由方向
bean 在构造时从 runtime 解析并自持。默认实现的基座是 `DefaultDriver.Dial(ctx, name, c)`：
公司 Driver 嵌入 `DefaultDriver` 并调用 `Dial` 即可复用选项、探测与构造日志，需要时再追加自己的
选项。公司/伞包 starter 可把自己的 `Driver` 作为**可选容器 bean** 提供
（`gs.Provide(func() StarterPulsar.Driver{...})`，因为是 bean，可在装配期注入从配置文件绑定的
配置）；`spring.messaging` 下每个实例都经它构建。没有该 bean 时 starter 通过
`OnMissingBean` 注册内置 `DefaultDriver` 作为默认 Driver bean。当容器中存在多个 Driver bean 时，实例可按名指定：
`spring.messaging.<name>.driver = <bean 名>`（未设置 = 按类型注入唯一 Driver bean；指定的
bean 不存在则启动失败）。不存在家族级回退桶；每个条目就是一个实例。

注意 `newLogger()` 把 pulsar 内部日志（连接/重连/lookup 失败）桥接进 go-spring 日志，
tag 为 `_app_def`，前缀 `pulsar: ` [driver.go:208-223]。

### 2. guard/wrap 机制 —— 精确包裹顺序与未保护面

消息 Driver 是唯一被声明、治理与观测的路径：

```
driver publish → PublishChain(EnsureID → LoadTest → govern → send)        [publisher.go]
  govern 声明 operation("send", topic) 并调用
  chain.Run(ctx, exec, op, send)
  —— 最外层 observe，内部 resilience（限流/熔断），最内层 fault；picker 为 nil
     （Pulsar 自己负责寻址）。观察器依据声明发射 span + messaging.client.* 指标 +
     访问日志；拒绝时返回 resilience 哨兵，发送根本不落线。
```

消费方向把每条投递的消息送入入站句柄（observe → admission → fault → handler）
[messaging.go]。

**未保护**：无。裸 `pulsar.Client` 包私有，messaging 的 publisher 与 consumer 是仅有的入口。

### 2.3 一次 driver 发布，逐层走读

`pub.Publish(ctx, msg)`，其中 `Key: "k"`、`Headers: h`、ctx 带压测标记
[messaging.go:104-131]：

1. header 拷贝：若 `traffic.IsLoadTest(ctx, prop)`，headers 被**复制**（绝不改调用方的 map）
   并追加 `x-load-test=1` [messaging.go:110-118]。
2. 信封 → `pulsar.ProducerMessage`：`Payload`、`Properties`（= headers）、**Key 仅在
   非空时设置** [messaging.go:119-125]。未映射：`Timestamp`（信封有，但 Pulsar 发布时间由
   服务端定）及一切 Pulsar 专有字段（OrderingKey、DeliverAt……）。
3. driver 的受治理 publisher 声明该次发布（`operation("send", topic)`）：方向决定 span
   名，`messaging.system`/`messaging.operation` 是有界的 label，topic 则是逐调用 Detail
   —— 只到 span 与日志，绝不成为 label。
4. `producer.Send(attemptCtx, pm)` —— 同步，阻塞到 broker ack；W3C trace 上下文从 attempt
   ctx 注入 `pm.Properties`，因此 traceparent 携带 executor 的 span。
5. resilience observer（唯一发射点）把结果记到 `messaging.client.operation.duration`
   （调用级）、`messaging.client.attempt.duration`（每次重试）与
   `messaging.client.active_requests`，并写一条访问日志。重试只由治理配置：publish 与
   consume 不带调用侧重试。重发或再跑一遍 handler 是第二个副作用，不是第二次尝试，所以
   文档不应给该 label 配置调度——写文档的人自己负责它的效果。

### 2.4 一次 driver 消费，逐层走读

`sub.Subscribe(handler)` 启动一个后台循环 [messaging.go:156-196]：

1. handler 先包 `messaging.Recover` —— panic 转为普通错误 → Nack → 重投，绝不会
   打穿 SDK goroutine [messaging.go:159-161]。
2. 循环 ctx 派生自 `context.WithoutCancel(ctx)` —— 只有 Close 显式取消，调用方 ctx
   取消不影响 [messaging.go:157]。
3. `c.Receive` → 循环从 `msg.Properties()`（`extractTraceContext`）提取上游 W3C trace，
   把消费声明（`operation("consume", topic)`）写到 handler ctx，再把 handler 放进
   `guard` 执行 —— resilience observer 依据声明开 consumer span、记录指标、写访问日志。
4. 压测标记：若生产者往 Properties 里写了 `x-load-test`，handler ctx 会经
   `prop.WithKind(ctx, traffic.KindLoadTest)` 重新打标（即上面的 `prop.Extract`）。
5. `fromPulsarMsg` 反向映射：Pulsar `Key()` → 信封 Key、`Payload()`、`Properties()` →
   Headers（含注入的 `traceparent` —— 消费侧 headers 会多出 key）、`PublishTime()` →
   Timestamp [messaging.go]。两个方向都保留 Key 与 Properties。
6. handler 出错 → `Nack`（按 Shared 订阅语义重投）+ 错误日志；成功 → `Ack(msg)`，
   ack 失败记 WARN（有重投风险）[messaging.go]。
7. 非 ctx 取消的 `Receive` 错误记日志后循环重试 [messaging.go]。

Close 顺序：取消循环 ctx → 等 `done`（在途 handler 收尾）→ `consumer.Close()`
[messaging.go:198-207]；publisher Close 只调 `producer.Close()` 且**丢弃其错误**
[messaging.go:134-136]。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.messaging.<name>.`（BindEach 按实例前缀绑定，不是绝对属性的 Pool
规则）。grep 得到 19 个 value tag（含 `driver`）—— 下表全覆盖。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `backend` | string | — | **必填**；必须为 `pulsar`，用于选择实现。 | — |
| `url` | string | — | **必填**（`expr:"$ != ''"`）。`pulsar://` 明文或 `pulsar+ssl://` TLS。同时构成 resilience 服务标签 `pulsar\|<url>` [starter.go:76]。 | 缺失/空 → 绑定期启动报错。 |
| `operation-timeout` | duration | 30s | producer/订阅/lookup 超时，传给 ClientOptions [driver.go:72]。 | 过低 → CreateProducer 间歇失败。 |
| `connection-timeout` | duration | 5s | TCP 连接超时 [driver.go:73]。 | — |
| `token` | string | — | JWT token 值，或 `token-from-file=true` 时的文件路径 [driver.go:86-90]。⚠ 认证优先级：mTLS cert+key 高于 token。 | token 错 → `ping=true` 时 Ping 探测启动失败。 |
| `token-from-file` | bool | false | 把 `token` 切换为路径解释。 | true 配了字面 token → 文件打开失败。 |
| `tls-trust-certs-file` | string | — | 校验 broker 的 PEM CA bundle [driver.go:74]。 | `pulsar+ssl://` 下缺失 → 探测期握手失败。 |
| `tls-cert-file` | string | — | 客户端证书；与 `tls-key-file` 成对时还经 `NewAuthenticationTLS` 成为 mTLS 认证器 [driver.go:84-85]。⚠ 只配 cert 不配 key → 静默无认证。 | — |
| `tls-key-file` | string | — | 与证书配对的客户端私钥 [driver.go:76]。 | — |
| `tls-allow-insecure` | bool | false | 关闭服务端证书校验。生产禁用。 | true → MITM 暴露。 |
| `tls-validate-hostname` | bool | false | 证书内主机名校验；默认保持 pulsar-client-go 默认值 [config.go:63-66]。 | — |
| `ping` | bool | false | 可选启动期 `TopicPartitions` 探测 [starter.go:107-114]。 | true → broker 挂了则中止启动；false → 到首次生产才暴露。 |
| `timeout` | duration | `""` | **同步生产**的静态调用超时，仅在没有推送规则时使用。 | — |
| `connect-timeout` | duration | `""` | 生产的静态建连预算（每次尝试）。 | — |
| `retry.*` | block | 无 | 生产的静态重试计划。不配 = 恰好一次：发送会造成二次消息。 | 配置它会重复投递。 |

发布走出站链（observe → 限流/熔断 → 放火）；每条**投递的消息**走入站路径（observe → admission → handler）。被拒绝的投递会 Nack，Pulsar 按 consumer 的负确认延迟重投。
| `health-check-topic` | string | `persistent://public/default/__health_check` | 探测目标；未分区 topic 的 lookup 即使不存在也成功 [config.go:72-76]。 | 分区/乱写 topic 名 → 探测报错挡启动。 |
| `metrics` | group | — | 结构绑定 `value:"${metrics}"` [config.go:79]。 | — |

`driver` key 为实例按名指定 Driver bean：不配置 → 装配由按类型注入的可选 Driver bean（见
§2.1）或内置 `DefaultDriver` 负责；配置 → 按名注入该 bean，指定的 bean 不存在则启动失败。


---

## 4. 验证与故障演练

### 4.1 启动期 ping 探测

```bash
docker stop pulsar && go run .    # 启动中止："pulsar broker probe failed on pulsar://..."
docker start pulsar && go run .   # admin health 端点应答后即可启动（§1 闸门）
```

### 4.2 消息往返（含 driver 映射字段存活）

按 §1 发布 `Key="user-42"`、`Headers={"h1":"v1"}`；在 handler 里打印
`m.Key, m.Headers["h1"], string(m.Payload)` —— 三者全部存活，Headers 里还多出注入的
`traceparent`。可用 example 的冒烟路径验证（`example/check.sh`）。

### 4.3 受保护 vs 未保护（治理标签检查）

```yaml
# conf/governance.yaml
spring:
  governance:
    driver: default
    resilience:
      breaker:
        enabled: true
        min-calls: 4
        failure-rate: 50
```

服务标签是 `pulsar:pulsar://127.0.0.1:6650` [starter.go:76]。停掉 broker 后：压
driver 的 `Publish` → 过阈值后熔断打开，调用快速失败
返回 resilience 哨兵错误，`messaging.client.*`（声明式操作）与 `resilience.client.*`
计数出现。未保护面的对比对象是 `producer.SendAsync` 与生命周期调用（`CreateProducer`/
`Subscribe`）：它们阻塞进 client 自身的重试/超时，没有哨兵、没有熔断。这个对比就是
§2.2 的边界。

### 4.4 指标 / span / 日志读取

- 原生：`curl -s :9091/metrics | grep pulsar_client_`（producer/consumer/连接统计；
  按实例独立 registry，实例间永不冲突 [publisher.go:85-100]）。
- OTel：声明式操作由 resilience 层发射名为 `publish` / `consume` 的 span（trace 经
  Properties 里的 W3C context 串联），外加 `messaging.client.operation.duration` 与
  `messaging.client.attempt.duration`；应用手动 span 名为 `pulsar.produce` /
  `pulsar.consume <topic>`，带 `messaging.system=pulsar` [consumer.go]。发流量后查 Jaeger
  （`:16686`）。
- 日志：driver handler/receive 错误与全部桥接的 client 内部日志落在 `_app_def` tag，
  前缀 `pulsar: `。

### 4.5 停机演练

SIGTERM → publisher 关闭自己的 producer 与 client；consumer 取消并排空接收循环后关闭
自己的 consumer 与 client。subscriber Close 先排空循环再 consumer.Close
[messaging.go:198-207]。观察日志干净退出；:9091 停止服务。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动失败 "pulsar broker probe failed" | broker 宕 / url 错 / 认证 / TLS | 修连通性；6650 开 ≠ 就绪，用 `:8080/admin/v2/brokers/health` 闸门。 |
| 没有 trace | 未 import starter-otel | 加上；所有助手在无它时是静默 no-op。 |
| handler 明明成功了消息却重投 | Ack 失败（已记 WARN）[messaging.go] | 检查 broker ack 权限；嫌疑见 §6。 |
| 消费者收不到消息 | 订阅名不对 / Shared 与 topic 语义 | `group` 与订阅 1:1；空 group 派生 `go-spring-<topic>` [messaging.go]。 |
| 期望 token 认证，broker 拒绝 | mTLS cert+key 已设置 → token 被忽略（优先级）[driver.go:83-90] | 去掉 cert/key，或放宽 broker 的 mTLS。 |
| handler panic 什么都不打死，但消息重现 | Recover 把 panic 转为 Nack | 预期行为；修 handler。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key | 17 个 value tag |
| 其中必填 | 1（`url`） |
| quickstart 前置外部依赖 | 1（Pulsar standalone） |
| "注意/坑"条数 | 8 |

设计嫌疑（审计台账）：client 包私有，不存在未治理路径；消费侧 ack 失败记 WARN；`producer.Close()` 无
错误返回，publisher Close 不会失败；无运行期 health indicator（ping
仅启动期 —— broker 后续宕机对 actuator 不可见）；`schema.json` 的
`metrics.enabled` 默认值与代码（true）不一致。
