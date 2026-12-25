# starter-nats producer — 使用说明

出站 NATS starter 的详细参考。概览见 [README_CN.md](README_CN.md)；
入站半边见 [../consumer](../consumer)。连接配置、TLS 与消息映射通过
[../common](../common) 与消费者共享。

**激活方式**：引入包并声明至少一个 `spring.messaging.publisher.<name>` 配置。
模块为 `gs.Module(gs.OnProperty("spring.messaging.publisher"))`，只有
`backend=nats` 的条目会被认领，每个条目生成一个 `messaging.Publisher` bean。
每个实例默认还注册一个 readiness/startup health indicator（名为
`nats-producer:<name>`）；`health=false` 可关闭。

## 1. Bean 生命周期

```
import _ "go-spring.org/starter-nats/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) 触发
        └─ conf.BindByBackend("${spring.messaging.publisher}", "nats")
              └─ Provide(newPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

newPublisher
  1. 内置 DefaultDriver bean，无条件注册——条目的 `driver` key 按名选它或公司 bean
  2. d.CreateProducerConn：重连/超时回调、认证、TLS、nats.Connect
  3. ping=true 时执行 common.CheckStartupConnectivity；失败会 drain 连接并让启动失败
  4. 在连接上构建治理链，再构建发布链（EnsureID + 压测标记）

Close（gs destroy）
  链头 Release(true)：先释放 executor，再 drain 连接，让在途订阅完成后再关 socket。
```

## 2. 发布路径

`Publish(ctx, topic, msg)`：

1. 信封转换为 `nats.Msg`：subject 每次调用指定，payload、headers 映射，排序 key
   放进保留的 `x-msg-key` header。
2. OTel propagator 把 W3C trace context 注入消息 headers；traffic propagator
   写入压测标记（未接相应组件时为 no-op）。
3. 消息依次经过发布链、治理链（observe → 限流/熔断 → fault）和 `PublishMsg`。

重试默认为零（恰好一次）：publish 非幂等，重试就是第二条消息。静态基线放在
`governance.*` 下，因为 `connect-timeout` 已被 NATS 拨号选项占用为顶层 key。

## 3. 配置项

所有 key 位于 `spring.messaging.publisher.<name>.` 下。

### 3.1 连接与探针

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `backend` | string | — | **必填**，必须是 `nats`。 |
| `driver` | string | "" | 本条目使用的 Driver bean 名。留空则取 `spring.nats.producer.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 |
| `spring.nats.producer.default-driver` | string | "" | 族级键，放在本实现自己的前缀下，与共享的 `spring.messaging.publisher` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 拼错 → 第一个继承它的条目启动失败。 |
| `url` | string | — | **必填**；服务器 URL，多地址用逗号分隔。 |
| `name` | string | "" | 上报给服务器的连接名。 |
| `username` / `password` / `token` | string | "" | 认证方式，三选一。 |
| `creds-file` / `nkey-file` | string | "" | NATS 2.x 凭据 / nkey seed。 |
| `max-reconnects` | int | 60 | `-1` 表示无限。 |
| `reconnect-wait` | duration | `2s` | 重连间隔。 |
| `connect-timeout` | duration | `5s` | 初次拨号预算。 |
| `ping` | bool | false | 启动连通性检查：driver 返回后执行一次有界的 flush 往返；失败会 drain 连接并让启动失败。 |
| `ping-timeout` | duration | `1500ms` | 单次启动往返预算。 |
| `health` | bool | true | 注册 readiness/startup indicator（`nats-producer:<name>`，探针为 `(*Publisher).Ping`）。 |

### 3.2 TLS

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `tls.enabled` | bool | false | 开启传输加密。 |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS 客户端证书对。 |
| `tls.ca-file` | string | "" | 校验服务器的 CA。 |
| `tls.server-name` | string | "" | SNI / 校验名。 |
| `tls.insecure-skip-verify` | bool | false | 跳过校验（禁止用于生产）。 |

### 3.3 治理基线

| Key | 类型 | 默认 | 行为 |
|---|---|---|---|
| `governance.timeout` | duration | 未设置 | 无推送规则时的静态调用超时。 |
| `governance.connect-timeout` | duration | 未设置 | 静态单轮连接预算。 |
| `governance.retry.*` | block | 无 | 静态重试计划；缺省 = 恰好一次。 |

## 4. 治理与可观测

- 服务标签为 `nats:<url>`——就是 `url` 字符串。同一服务器列表上的所有 publisher
  实例共享限流/熔断状态。
- 每次 publish 声明 operation（`messaging.system=nats`、
  `messaging.operation=send`，subject 作为 detail），由 executor 发出 span、
  时延指标、调用计数与 access log。
- access log tag 为 `nats.access`。
- 自定义 Driver 可设置 `DefaultDriver.Observe` 替换方向级 OTel observer；
  否则 starter 为 `go-spring.org/starter-nats/producer` 作用域创建一个。

## 5. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动失败 `startup connectivity check failed` | 服务器不可达或认证/TLS 错误 | 修正连通性或凭据；检查只在 `ping=true` 时运行。 |
| publish 被重试/重复 | 声明了 `governance.retry.*` | publish 非幂等，删除重试计划。 |
| 有治理规则但没限流 | 走了自定义的未治理路径 | 原始连接包私有；只有 `Publish` 受治理。 |
| 没有 trace/指标 | 未引入 `starter-otel` | executor 与连接状态计数器依赖 OTel 全局设施。 |

## 6. 设计说明

- 每个实例默认注册 health indicator（`health=true`）：名称为
  `nats-producer:<name>`，探针为 `(*Publisher).Ping`（一次 flush 往返），
  经 collector 默认进入 readiness + startup（不含 liveness）。
- 原始连接包私有：Publisher 是唯一入口。
- 自定义 `Driver` 只替换生产者连接装配；治理仍在上一层，即 Publisher bean。
