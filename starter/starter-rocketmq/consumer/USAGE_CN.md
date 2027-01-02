# starter-rocketmq consumer — 使用说明

入站 RocketMQ starter 的详细参考。概览见 [README_CN.md](README_CN.md)；
出站半边见 [../producer](../producer)。连接配置与身份值通过
[../common](../common) 与生产者共享。

**激活方式**：引入包并声明至少一个 `spring.messaging.consumer.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.consumer"))`，只有
`backend=rocketmq` 的条目会被认领，每个条目生成一个 `gs.Server`。每个实例默认
还注册一个 readiness/startup health indicator（名为
`rocketmq-consumer:<name>`）；`health=false` 可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-rocketmq/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) 触发
        └─ conf.BindByBackend("${spring.messaging.consumer}", "rocketmq")
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

配置绑定阶段先执行 ConnConfig.Validate()：access-key/secret-key 只设一边会在
绑定阶段失败，不进入 NewConsumer。

NewConsumer
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreatePushConsumer：consumer 选项、group、NewPushConsumer（未启动）
  3. ping=true 时执行 common.Probe：在 ping-timeout 内对 name server 做 TCP
     拨号扫描；失败直接返回错误，不 Shutdown 未启动的 consumer（SDK 对未启动对象
     调用 Shutdown 会 panic）
  4. 构建 inbound handle；用 recover 与可选 middleware 包装应用唯一的 handler

Run —— 就绪信号后按 selector TAG * Subscribe 每个 topic，再 Start，然后阻塞到
       ctx 取消或 Stop 被调用。Run 只负责启动与阻塞；once 保护的清理归 Stop：取消
       等待，只在 Start 成功后调用 Shutdown push consumer（未启动时不调用），再等 SDK
       回调里还在处理的批次跑完；之后 SDK 再投递的批次直接交回重投。因此 Stop 可重入，
       并返回 Shutdown 错误。
```

## 2. 投递语义

每条消息在 SDK 回调上同步处理：

1. 从 user properties 恢复压测标记，再提取生产者的 W3C trace，使 consumer
   span 嵌套在其下。
2. 投递经过 inbound handle：observe → admission（限流/隔离/放火）→ handler。
3. handler 成功返回 `ConsumeSuccess` 并 ack。
4. handler 失败记 Error 并返回带错误的 `ConsumeRetryLater`；治理拒绝记 Warn
   并返回不带错误的 `ConsumeRetryLater`，避免把繁忙实例误报为毒消息。两者都会
   让 RocketMQ 重投。

信封映射：`Key` 取 KEYS property，`Payload` 取 body，`Headers` 取全部 user
properties，`Timestamp` 取 `StoreTimestamp`。不支持 tag：订阅 selector 固定为
`TAG *`，tag 过滤消费需要原生 client。

## 3. 配置项

所有 key 位于 `spring.messaging.consumer.<name>.` 下。

### 3.1 连接与探针

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须是 `rocketmq`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.rocketmq.consumer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.rocketmq.consumer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.consumer` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `name-servers` | list | — | **必填**（至少一个）；RocketMQ NameServer 地址列表。 |
| `instance-name` | string | "" | 客户端实例名；空 = SDK 默认。 |
| `access-key` / `secret-key` | string | "" | ACL 凭据；必须成对设置或都留空，成对检查在绑定期 `Validate()`。 |
| `ping` | bool | false | 启动 TCP 探针：首个可达 name server 即成功，整个扫描共享一个 `ping-timeout` 预算；失败让启动失败。 |
| `ping-timeout` | duration | `1500ms` | 仅 TCP dial 探活的预算（SDK 无 TLS，不做 TLS 握手/认证/请求）。 |
| `health` | bool | true | 注册 readiness/startup indicator（`rocketmq-consumer:<name>`，探针为 `(*Consumer).Ping`）。 |

没有 TLS key。`github.com/apache/rocketmq-client-go/v2` v2.1.2 不支持 TLS：模块里没有引入
`crypto/tls`，连 name server 和 broker 走的是 `net.Dialer.DialContext` 的裸 TCP 连接
（`internal/remote/tcp_conn.go`），所以 starter 无从暴露。`access-key`/`secret-key` 是 ACL 凭证，不是传输层安全。

### 3.2 消费者身份

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `group` | string | — | **必填**；RocketMQ consumer group（集群模式，组内竞争消费）。 |
| `topics` | list | — | **必填**（至少一个）；每个 topic 都在该 group 下订阅，handler 收到来源 topic。 |

## 4. 治理与可观测

- 服务标签为 `rocketmq:<逗号拼接的 name-servers>`。同一列表上的 consumer
  实例共享限流/熔断状态。
- 每次投递声明 `messaging.system=rocketmq`、
  `messaging.operation=process`，topic 作为 detail（不进指标标签）。
- access log tag 为 `rocketmq.access`。

## 5. 健康探针

`(*Consumer).Ping` 是对配置 name server 的有界 TCP 拨号扫描，使用调用方 ctx
的 deadline（没有则一秒）。它报告 name server 可达性，不是 broker 往返：
rocketmq-client-go 的公开 `PushConsumer` 接口没有网络存活探测方法（接口里的
`GetOffsetDiffMap` 只读本地队列）。ACL 错误与 broker 掉线会在首次使用时暴露。

## 6. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `rocketmq name server probe failed on` | `name-servers` 错误或不可达 | 修正列表；探针只在 `ping=true` 时运行。 |
| 启动失败 `access-key and secret-key must be set together` | ACL key 只设了一边（绑定期 `Validate()` 拒绝） | 两个都设或都留空。 |
| 新 topic 订阅失败 | name server 上路由尚未可见 | 先创建 topic，等它出现后再启动。 |
| 消费者一直重投 | handler 返回错误 → `ConsumeRetryLater` | 修 handler；在内部实现重试/死信。 |
| 没有 trace/指标 | 未引入 `starter-otel` | inbound handle 依赖 OTel 全局设施。 |
| 看不到 SDK 日志 | starter 不桥接 rlog | 查看 stderr，用 `ROCKETMQ_GO_LOG_LEVEL` 调级。 |

## 7. 设计说明

- 每个实例默认注册 health indicator（`health=true`）：名称为
  `rocketmq-consumer:<name>`，探针为 `(*Consumer).Ping`，经 collector 默认
  进入 readiness + startup（不含 liveness）。
- 原始 push consumer 包私有：Consumer 是唯一受治理入口。
- 自定义 `Driver` 只替换消费者装配；治理仍在上一层，即 Consumer bean。
