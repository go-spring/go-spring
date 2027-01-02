# starter-pulsar producer — 使用说明

出站 Pulsar starter 的详细参考。概览见 [README_CN.md](README_CN.md)；
入站半边见 [../consumer](../consumer)。连接配置、TLS 与消息映射通过
[../common](../common) 与消费者共享。

**激活方式**：引入包并声明至少一个 `spring.messaging.publisher.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.publisher"))`，只有
`backend=pulsar` 的条目会被认领，每个条目生成一个 `messaging.Publisher` bean。
每个实例默认还注册一个 readiness/startup health indicator（名为
`pulsar-producer:<name>`）；`health=false` 可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-pulsar/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) 触发
        └─ conf.BindByBackend("${spring.messaging.publisher}", "pulsar")
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateProducerClient：ClientOptions（超时、认证、TLS）+ pulsar.NewClient
  3. ping=true 时执行 common.Probe；失败会关闭刚建好的 client 并让启动失败
  4. 在 client 之上构建治理发布链

Close（gs destroy）
  先关闭所有按 topic 缓存的 producer，再关闭 client，最后关闭治理 executor；
  整段由 sync.Once 保护，Close 幂等，重复调用直接返回 nil。
```

## 2. 发布路径

`Publish(ctx, topic, msg)`：

1. publisher 解析该 topic 的 producer，首次使用时创建并缓存（Pulsar 的
   producer 绑定单个 topic）。
2. 信封转换为 `pulsar.ProducerMessage`：payload、headers 作为 properties，
   非空时设置排序 key。
3. OTel propagator 把 W3C trace context 注入消息 properties；traffic
   propagator 写入压测标记（未接相应组件时为 no-op）。
4. 消息依次经过发布链、治理发送（observe → 限流/熔断 → fault）和
   `Producer.Send`。

重试默认为零（恰好一次）：send 非幂等，重试就是第二条消息。治理 `retry.*` 同样不会重发，
除非实例设 `retry-writes=true`（只对调用方保证幂等的发送开启），并自己承担重复的后果。静态基线 key 位于
顶层（`timeout`、`retry.*`），保持该后端既有的配置形状。

## 3. 配置项

所有 key 位于 `spring.messaging.publisher.<name>.` 下。

### 3.1 连接与探针

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须是 `pulsar`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.pulsar.producer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.pulsar.producer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.publisher` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `url` | string | — | **必填**；Pulsar 服务 URL，如 `pulsar://127.0.0.1:6650`。 |
| `operation-timeout` | duration | `30s` | 创建 producer、订阅、查询 topic 的超时。 |
| `connection-timeout` | duration | `5s` | TCP 连接预算。 |
| `token` | string | "" | JWT token；`token-from-file=true` 时必须非空，写 token 文件路径。 |
| `token-from-file` | bool | false | 把 `token` 解释为文件路径；`token` 为空时绑定期失败。 |
| `ping` | bool | false | 启动连通性检查：driver 返回后查询 `health-check-topic`；失败会关闭 client 并让启动失败。 |
| `health-check-topic` | string | `persistent://public/default/__health_check` | 启动探针与运行时健康探针使用的 topic。 |
| `health` | bool | true | 注册 readiness/startup indicator（`pulsar-producer:<name>`，探针为 `(*Publisher).Ping`）。 |

配置绑定时调用 `ConnConfig.Validate()`：`token-from-file=true` 且 `token` 为空，
或 `tls-cert-file`/`tls-key-file` 只设一边，都会在绑定期失败。

### 3.2 TLS

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `tls-trust-certs-file` | string | "" | 受信 CA 证书 PEM 包。 |
| `tls-cert-file` / `tls-key-file` | string | "" | mTLS 客户端证书对，必须成对设置（单边在绑定期失败）；两者都设置时还会作为 TLS 认证 provider。 |
| `tls-allow-insecure` | bool | false | 关闭服务器证书校验（禁止用于生产）。 |
| `tls-validate-hostname` | bool | false | 用证书校验 broker 主机名。 |

### 3.3 治理基线

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `timeout` | duration | 0 | 无推送规则时的静态调用超时。 |
| `retry.*` | block | 无 | 静态重试计划；缺省 = 恰好一次。只有 `retry-writes=true` 时才对发送生效。 |
| `retry-writes` | bool | false | 解除发送的不重试保护：只有设为 true，治理重试才会重发；未设时重试规则不会重发；设置后重复发送由配置者负责。 |

## 4. 治理与可观测

- 服务标签为 `pulsar:<经 RedactURL 脱敏的 url>`。同一 URL 上的所有 publisher
  实例共享限流/熔断状态。
- 每次 publish 声明 operation（`messaging.system=pulsar`、
  `messaging.operation=send`，topic 作为 detail），由 executor 发出 span、
  时延指标、调用计数与 access log。
- access log tag 为 `pulsar.access`。
- Pulsar 这里没有接入 observe-only interceptor 钩子；治理层在调用点应用，
  因此是唯一能拦截发送的位置。

## 5. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `pulsar broker probe failed` | broker 不可达或认证/TLS 错误 | 修正连通性或凭据；探针只在 `ping=true` 时运行。 |
| publish 被重试/重复 | 声明了 `retry.*` 且 `retry-writes=true` | send 非幂等，保持 `retry-writes=false` 或删除重试计划。 |
| 按 topic 创建 producer 失败 | topic 不存在且 broker 禁止自动创建 | 创建 topic，或在 broker 上开启自动建 topic。 |
| 没有 trace/指标 | 未引入 `starter-otel` | executor 依赖 OTel 全局设施。 |

## 6. 设计说明

- 每个实例默认注册 health indicator（`health=true`）：名称为
  `pulsar-producer:<name>`，探针为 `(*Publisher).Ping`。SDK 没有连接级 ping，
  所以 Ping 对 `health-check-topic` 做一次分区元数据查询（一次 broker 往返），
  由调用方 ctx 限界（无 deadline 时用 1 秒）。经 collector 默认进入
  readiness + startup（不含 liveness）。
- client 与按 topic 缓存的 producer 都是包私有的：Publisher 是唯一入口。
- 自定义 `Driver` 只替换生产者 client 装配；治理仍在上一层，即 Publisher bean。
