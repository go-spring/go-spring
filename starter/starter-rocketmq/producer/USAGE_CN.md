# starter-rocketmq producer — 使用说明

出站 RocketMQ starter 的详细参考。概览见 [README_CN.md](README_CN.md)；
入站半边见 [../consumer](../consumer)。连接配置与身份值通过
[../common](../common) 与消费者共享。

**激活方式**：引入包并声明至少一个 `spring.messaging.publisher.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.publisher"))`，只有
`backend=rocketmq` 的条目会被认领，每个条目生成一个 `messaging.Publisher` bean。
每个实例默认还注册一个 readiness/startup health indicator（名为
`rocketmq-producer:<name>`）；`health=false` 可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-rocketmq/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) 触发
        └─ conf.BindByBackend("${spring.messaging.publisher}", "rocketmq")
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateProducer：凭据成对检查、producer 选项、NewProducer、Start
  3. ping=true 时执行 common.Probe：在 ping-timeout 内对 name server 做 TCP
     拨号扫描；失败会关掉刚创建的 producer 并让启动失败
  4. 在 producer 上构建治理链，再构建发布链（EnsureID + 压测标记）

Close（gs destroy）
  链头 Release()：producer 在 raw 尾部 Shutdown。
```

## 2. 发布路径

`Publish(ctx, topic, msg)`：

1. 信封转换为 `primitive.Message`：topic 每次调用指定，payload、`Key` 走
   `WithKeys`，每个 header 变成一个 user property。
2. 发布链补上 message id 与压测标记。
3. 消息经过治理链：observe → 限流/熔断 → fault → `SendSync`；W3C trace
   context 用 attempt ctx 注入 user properties。
4. executor 是唯一发射点：span、时延指标、调用计数与 access log。

重试默认为零（恰好一次）：publish 非幂等，重试就是第二条消息。SDK 自带的
`retry` 是另一个开关，不要两边同时开。

## 3. 配置项

所有 key 位于 `spring.messaging.publisher.<name>.` 下。

### 3.1 连接与探针

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须是 `rocketmq`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.rocketmq.producer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.rocketmq.producer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.publisher` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `name-servers` | list | — | **必填**（至少一个）；RocketMQ NameServer 地址列表。 |
| `instance-name` | string | "" | 客户端实例名；空 = SDK 默认。 |
| `access-key` / `secret-key` | string | "" | ACL 凭据；必须成对设置或都留空。 |
| `ping` | bool | false | 启动 TCP 探针：首个可达 name server 即成功，整个扫描共享一个 `ping-timeout` 预算；失败让启动失败。 |
| `ping-timeout` | duration | `1500ms` | 启动探针预算。 |
| `health` | bool | true | 注册 readiness/startup indicator（`rocketmq-producer:<name>`，探针为 `(*Publisher).Ping`）。 |

没有 TLS key。`github.com/apache/rocketmq-client-go/v2` v2.1.2 不支持 TLS：模块里没有引入
`crypto/tls`，连 name server 和 broker 走的是 `net.Dialer.DialContext` 的裸 TCP 连接
（`internal/remote/tcp_conn.go`），所以 starter 无从暴露。`access-key`/`secret-key` 是 ACL 凭证，不是传输层安全。

### 3.2 治理基线

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `timeout` | duration | 未设置 | 无推送规则时的静态调用超时。 |
| `connect-timeout` | duration | 未设置 | 静态单轮连接预算。 |
| `retry.*` | block | 无 | 静态重试计划；缺省 = 恰好一次。 |

基线是顶层的，不放在 `governance` 下：RocketMQ 自己没有顶层的
`connect-timeout` key。

## 4. 治理与可观测

- 服务标签为 `rocketmq:<逗号拼接的 name-servers>`。同一列表上的 publisher
  实例共享限流/熔断状态。
- 每次 publish 声明 `messaging.system=rocketmq`、
  `messaging.operation=send`，topic 作为 detail（不进指标标签）。
- access log tag 为 `rocketmq.access`。
- producer group 由实例名派生，为 `go-spring-<name>`。

## 5. 健康探针

`(*Publisher).Ping` 是对配置 name server 的有界 TCP 拨号扫描，使用调用方 ctx
的 deadline（没有则一秒）。它报告 name server 可达性，不是 broker 往返：
rocketmq-client-go 的公开 `Producer` 接口没有存活探测方法，而发送会真的投递
一条消息。ACL 错误与 broker 掉线会在首次使用时暴露。

## 6. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `rocketmq name server probe failed on` | `name-servers` 错误或不可达 | 修正列表；探针只在 `ping=true` 时运行。 |
| 启动失败 `access-key and secret-key must be set together` | ACL key 只设了一边 | 两个都设或都留空。 |
| publish 被重试/重复 | 声明了 `retry.*` | publish 非幂等，删除重试计划。 |
| 没有 trace/指标 | 未引入 `starter-otel` | executor 依赖 OTel 全局设施。 |
| 看不到 SDK 日志 | starter 不桥接 rlog | 查看 stderr，用 `ROCKETMQ_GO_LOG_LEVEL` 调级。 |

## 7. 设计说明

- 每个实例默认注册 health indicator（`health=true`）：名称为
  `rocketmq-producer:<name>`，探针为 `(*Publisher).Ping`，经 collector 默认
  进入 readiness + startup（不含 liveness）。
- 原始 producer 包私有：Publisher 是唯一受治理入口。
- 自定义 `Driver` 只替换生产者装配；治理仍在上一层，即 Publisher bean。
