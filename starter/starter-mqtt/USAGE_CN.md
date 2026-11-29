# starter-mqtt 使用参考

详细使用参考。概览见 [README_CN.md](README_CN.md)。协议语义以
[MQTT 5](https://docs.oasis-open.org/mqtt/mqtt/v5.0/mqtt-v5.0.html) 为准，客户端 API 是
[paho.golang/autopaho](https://github.com/eclipse/paho.golang)。以下均为 go-spring 的增量。
说明：本 starter 没有 `example-otel`，可观测性部分为源码核对，未做端到端冒烟。

**激活**：出现任意 `spring.messaging.*` 配置即激活（`gs.Module(gs.OnProperty("spring.messaging"))`）。
每个条目是一个实例，`backend` 值选择实现。同名还会
注册一个 broker 中立的 `messaging.Driver` bean。

---

## 1. 完整示例工程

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
    go-spring.org/spring           v1.3.x
    go-spring.org/starter-mqtt     latest
    go-spring.org/starter-actuator latest   // 可选：探针 + /metrics
    go-spring.org/starter-otel     latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "demo/service"

    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-mqtt"
    _ "go-spring.org/starter-otel"
)

func main() { gs.Run() }
```

**service.go** —— 注入自动注册的 Driver：

```go
package service

import (
    "context"

    "go-spring.org/cloud/messaging"
    "go-spring.org/spring/gs"
)

type Service struct {
    // starter 以配置条目名注册该 bean。
    Driver messaging.Driver `autowire:"a"`
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) error {
            pub, err := s.Driver.NewPublisher(ctx, "sensors/temp")
            if err != nil {
                return err
            }
            defer pub.Close()
            if err := pub.Publish(ctx, &messaging.Message{
                Key:     "sensor-1",
                Payload: []byte("21.5"),
            }); err != nil {
                return err
            }

            sub, err := s.Driver.NewSubscriber(ctx, "sensors/temp", "")
            if err != nil {
                return err
            }
            defer sub.Close()
            return sub.Subscribe(ctx, func(ctx context.Context, m *messaging.Message) error {
                // m.Key == "sensor-1"；headers 里带 message-id 与 trace context。
                return nil
            })
        }
    })
}
```

**conf/app.properties**：

```properties
spring.messaging.a.backend=mqtt

spring.messaging.a.broker=tcp://127.0.0.1:1883
spring.messaging.a.client-id=demo-publisher

# MQTTS：broker 改为 ssl://host:8883 并打开 tls 组：
# spring.messaging.a.tls.enabled=true
# spring.messaging.a.tls.ca-file=/etc/mqtt/ca.pem
# spring.messaging.a.tls.cert-file=/etc/mqtt/client-cert.pem
# spring.messaging.a.tls.key-file=/etc/mqtt/client-key.pem

spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
```

**验证**（broker 见 [example/docker-compose.yml](example/docker-compose.yml)）：

```bash
docker compose -f example/docker-compose.yml up -d
go run .
curl -s :9370/metrics | grep -E 'messaging_client'
grep _app_mqtt_access app.log | tail -2
cd example && ./check.sh
```

---

## 2. 装配与时机

### 2.1 Bean 生命周期

```
import starter-mqtt
  └─ gs.Module(OnProperty("spring.messaging.publisher|consumer"))：每个方向一个模块
        └─ conf.BindByBackend("${spring.messaging.publisher|consumer}", "mqtt")
             → 每个 <name> 条目一份 PublisherConfig / ConsumerConfig
              └─ Provide(newPublisher).Name(<name>).Destroy((*Publisher).Close)
              └─ Provide(newConsumer).Name(<name>)（gs.Server）

gs.Run()
  ├─ 构造 newPublisher / newConsumer：
  │    1. Driver bean 注入——有公司 Driver 用之，否则 DefaultDriver
  │    2. Driver.CreatePublisher / CreateConsumer：
  │       - 解析 broker URL，构建 autopaho.ClientConfig
  │         （client id、凭据、clean start、keep-alive、connect timeout、TLS）
  │       - 安装该方向的回调：消费者的投递路由与重连恢复；发布侧不装任何回调
  │       - 启动 autopaho.NewConnection（异步、自动重连）
  │    3. AwaitConnection，受 connect-timeout 限制：broker 不可达、凭据错误或 TLS 不匹配
  │       会中断启动；连接失败则断开
  ├─ 方向 bean 各自挂载自己的 executor / 入站句柄与（消费者）订阅表
  └─ SIGTERM → Publisher.Close / ConsumerConn.Close：Disconnect，1s 宽限
```

没有独立的 `Init` 阶段。注意 autopaho 会在后台持续重连；构造期只决定**首次**连接是否成功。

### 2.2 守卫/包装机制

autopaho 没有可拒绝请求的中间件，因此没有透明的 client 包装。缝是方向 bean 自持的
治理层，由调用点驱动：

```
方向 bean 自己持有 executor 与 traffic convention：
  p.exec = runtime.ExecutorFor("mqtt", "mqtt:<broker>", nil, c.Governance)
  p.prop = runtime.Traffic

driver publish → PublishChain(EnsureID → LoadTest → govern → publishMessage)
  govern 声明 operation("send", topic) 并调用 chain.Run(ctx, exec, op, publishMessage)
  publishMessage = 把 W3C 与 traffic marker 注入 User Properties → cm.Publish(ctx, pub)
```

包装顺序（外→内）：**放火 → resilience observe（读声明并发射 span、调用级/尝试级直方图、
访问日志）→ resilience 策略（限流/熔断/重试）→ autopaho Publish**。service label 为
`mqtt:<broker-url>`——按 broker，不按 topic。

**不受治理的部分**：无。裸 `*autopaho.ConnectionManager` 是包私有的，messaging 的
Publisher/Subscriber 是仅有的入口。

### 2.3 一次发布与一次消费，逐层走读

**Driver 发布** `pub.Publish(ctx, &messaging.Message{...})`：

1. `messaging.EnsureMessageID` 在缺失时盖上 `message-id`。
2. Headers 变成 user properties；`Key` 变成保留的 `x-msg-key` 属性。
3. 声明 operation（`messaging.system`、`messaging.operation`、topic 在 Detail），
   在 publisher 的 resilience executor 下运行。
4. 发送时把尝试上下文的 W3C trace context 与 load-test marker 注入 user properties，
   然后以 QoS 1 调用 `ConnectionManager.Publish`。
5. 被拒绝（限流/熔断）时返回 resilience 哨兵错误，底层发布不会发生。

**Driver 消费** —— `sub.Subscribe(ctx, handler)`：

1. handler 先被 `messaging.Recover` 包装（panic → error），并跑在消费者的入站句柄里：
   observe → admission（限流/并发/放火）→ handler。
2. handler 注册进 client 的 topic 注册表；某 topic 的第一个 handler 发起 SUBSCRIBE（QoS 1）。
   非空 `group` 订阅 `$share/<group>/<topic>`；注册表以投递时的 topic 为 key。
3. 每次重连后，所有仍存活的 topic 会被重新订阅（autopaho 在底下重连，会话状态未必保留）。
4. 每次投递，路由从 user properties 提取 W3C trace context 与 traffic marker，构建信封
   （headers；`Key` 从 `x-msg-key` 提起；`Timestamp` 保持零值——MQTT 没有发布时刻属性），
   并在 consume operation 下运行 handler。
5. handler 出错 → 记日志；MQTT 没有应用级 ack/nack，因此不重投。
6. `sub.Close()` 移除 handler；某 topic 的最后一个 handler 会退订。

driver 固定 QoS 1（`defaultQoS`）、发布时 `retained=false`；retained 消息、自定义 QoS、
通配符订阅不在建模范围内。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.messaging.<name>.` 下；每个条目都是实例，其 `backend` 选择实现，
由 `conf.BindByBackend` 只认领匹配的条目。

| Key | 类型 | 默认值 | 行为 / 交互 | 配错后果 |
|-----|------|--------|-------------|----------|
| `backend` | string | — | **必填**；必须为 `mqtt`，用于选择实现。 | — |
| `driver` | string | `?` | 指定装配该实例的 `Driver` bean。`?` = 按类型注入唯一的 `Driver` bean；具名必须存在。 | 指定不存在的 bean → 启动失败。 |
| `broker` | string | — | **必填**（`expr:"$ != ''"`），如 `tcp://host:1883`，MQTTS 用 `ssl://`。同时作为治理 service label `mqtt:<broker>`。 | 缺失 → 绑定错误并指名实例。 |
| `client-id` | string | "" | 呈现给 broker；为空由库生成。⚠ broker 拒绝同一 client-id 的两个活动连接——多副本需不同 id。 | 重复 id → 运行期连接互踢，而非启动期报错。 |
| `username` / `password` | string | "" | broker 鉴权。 | 错误 → 启动期快速失败。 |
| `clean-session` | bool | true | 首次连接使用 Clean Start：丢弃 broker 上的既有会话状态。`false` + 稳定 client-id 可获得离线消息排队语义。 | 见 [MQTT 5 规范 §3.1](https://docs.oasis-open.org/mqtt/mqtt/v5.0/mqtt-v5.0.html)。 |
| `keep-alive` | duration | 30s | PING 间隔。 | 过长 → 死连接发现慢。 |
| `connect-timeout` | duration | 10s | 约束启动期 AwaitConnection；`0` 表示不限制。 | 0 + broker 宕机 → 启动等到上下文结束。 |
| `tls.enabled` | bool | false | 启用 `security` 客户端 TLS；需配 `ssl://` broker URL。 | 明文 broker + 开 tls → 启动期连接失败。 |
| `tls.ca-file` / `cert-file` / `key-file` | string | — | CA / 双向 TLS 客户端材料，创建时 `BuildClient()`。 | 配置不全 → 启动期 Build 错误。 |
| `tls.server-name` / `insecure-skip-verify` | string/bool | — | SNI 覆盖 / 跳过校验。 | — |
| `governance.timeout` | duration | 0 | 发布的静态调用超时，仅在没有推送规则时使用。 | — |
| `governance.connect-timeout` | duration | 0 | 发布的静态建连预算（每次尝试）。 | — |
| `governance.retry.*` | block | 无 | 发布的静态重试计划。不配 = 恰好一次：发布会造成二次消息。 | 配置它会重复投递。 |

Key：8 个平铺 key（含 `driver`）+ `tls` 组（6 个子 key）+ `governance` 组
（timeout / connect-timeout / retry.\*）。**1 个必填**（`broker`）。没有 will 配置。

---

## 4. 验证与故障演练

### 4.1 启动快速失败（broker 宕机）

```bash
docker stop <mosquitto> || true
go run .    # 以 "mqtt: connect failed: ..." 退出
docker start <mosquitto> && go run .   # 正常启动
```

### 4.2 guarded 与未 guarded 路径

为 `mqtt:tcp://127.0.0.1:1883` 配置限流/熔断：

```yaml
spring:
  governance:
    driver: default
    resilience:
      mqtt:tcp://127.0.0.1:1883:
        rateLimiter: { limit: 1, period: 1s }
```

压 driver `Publish` → 拒绝以 resilience 哨兵错误体现。策略热更新，无需重启（治理中心）。

### 4.3 消息往返与映射存活

用 driver 发布带 `Key`/`Headers` 的信封、用 driver 订阅消费。在 MQTT 5 上，
**Payload、Key、Headers 都会存活**（Key 走 `x-msg-key`，headers 走 user properties）；
`Timestamp` 到达时为零值——MQTT 没有发布时刻属性。Trace context 走同一组 user
properties，因此生产者与消费者 span 可串联。

### 4.4 可观测性读取

- 访问日志：tag `_app_mqtt_access`。每次守卫调用一条：`messaging.system=mqtt`、
  `messaging.operation=publish|consume`、`messaging.destination.name=<topic>`、
  `status=<ok|error>`、拒绝时的 `resilience.error_type=...`、`duration_ms=...`。
- 指标，均在 `messaging.client.*` 下：调用级 `operation.duration`、尝试级
  `attempt.duration`、在途 `active_requests`，以及 `resilience.client.calls`。
  topic 从不做指标标签。
- 连接状态计数器：`messaging.client.connection.state_changes`
  （`messaging.system=mqtt`，`state=connected|lost|connect_error`），由 autopaho 回调驱动。
- Span：发布与消费各开一个 span。MQTT 5 user properties 承载 W3C 上下文，两侧是
  **同一条 trace**。没有 starter-otel 的 OTel 全局时全部静默。
- 生命周期日志（tag `_app_def`）：connected（Info）、connection lost / connect failed（Warn）。

```bash
curl -s :9370/metrics | grep -E 'messaging_client_(operation_duration|attempt_duration|active_requests|connection_state_changes)'
```

### 4.5 优雅关闭

`SIGTERM` → `Client.Close()` → `Disconnect`，1s 宽限。autopaho 停止重连循环；本 starter
不配置 will 消息。

---

## 5. 排障

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 启动失败 "mqtt: connect failed: ..." | broker 不可达 / 凭据错误 / TLS 不匹配 | 构造期会等待首次连接；修网络或配置。 |
| 启动挂起（无错误） | `connect-timeout=0` + 黑洞地址 | 保留有限超时；0 表示不限制。 |
| 重连风暴 / 客户端被踢 | 多副本共用 `client-id` | 分配不同的 id（broker 强制唯一）。 |
| 无 trace/metric/访问日志 | 未引入 starter-otel | resilience 层按声明发射。 |
| handler 错误消失 | driver 只记日志——MQTT 无应用级 nack | 在 handler 内自行处理重试。 |
| TLS 配置似乎无效 | broker URL 仍是 `tcp://` | 改用 `ssl://` 并开 `tls.enabled`。 |

---

## 6. 设计体检

| 指标 | 数值 |
|------|------|
| 配置 key | 14（8 平铺 + tls 6） |
| 必填 | 1（`broker`） |
| quickstart 外部依赖 | 1（MQTT broker——docker compose 的 mosquitto） |
| "注意/坑"条数 | 6 |

设计嫌疑（审计台账）：

- driver 的 handler 错误只记日志；MQTT 没有应用级 nack，重投无法表达。
- 治理只在 messaging Driver 路径；裸连接管理器包私有，不存在未治理入口。
- 不注册 health indicator——刻意为之：本 starter 只保留 messaging 语义。
- `schema.json` 跟随条目形状（`spring.messaging.<name>`），包含 tls 子 key。
