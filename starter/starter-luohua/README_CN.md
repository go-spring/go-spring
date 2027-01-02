# Starter Luohua

[English](README.md) | [中文](README_CN.md)

**公司级聚合（伞包）starter**（*聚合/profile* 原型）：把 go-spring 再基线到一家假想公司的约定上——
通过既有 go-spring 标准组件的**公开扩展缝**来接线它们，绝不重新实现。

空白导入并配置 `spring.luohua.*`：

```go
import _ "go-spring.org/starter-luohua"
```

准则——*标准组件 + 公司自定义位*：luohua 提供的每个默认，背后都有一个显式缝
（配置键 / `Register*` 驱动注册表 / `OnMissingBean` 默认），让"用了标准组件但想在关键位置自定义"的团队能改。
若某 luohua 默认必须走私有路径才能生效，错的是缝，不是默认。

## 目前再基线了什么

### wire 词表 — `spring.luohua.propagate.*`

| 键 | 默认 | 含义 |
| --- | --- | --- |
| `propagate.load-test-header` | 空 | 覆盖 propagator 的 header 名，让压测标识的探测/注入用 luohua 自己的 header（G1 缝）。gRPC metadata 键由小写派生。 |
| `propagate.headers` | 空 | luohua 具名 header propagator 全链路携带的业务头（`X-Tenant`、`X-User`…）。它们挂在 OTel 全局 propagator 上，http-client / gin / echo / grpc 全部生效。 |
| `observability.fields` | 空 | luohua 在每个 span 上露出的上下文字段（与 `propagate.headers` 同名，如 `X-Tenant`）。在抽取头的那一刻挂到请求 context 上。 |

具名 header propagator 以名字 `luohua` 注册进 `starter-otel/trace`（G2 缝）。要让它跑起来，
把它复合进全局 propagator：

```properties
spring.observability.trace.propagator=w3c,luohua
spring.luohua.propagate.headers=X-Tenant
```

只注册没意义——没人列它的名字就不会运行。

### 身份 — `spring.luohua.identity.*`

| 键 | 默认 | 含义 |
| --- | --- | --- |
| `secret` | 必填 | 共享 HMAC 密钥。存在即装配一个 `LuohuaSSO` `security.TokenValidator` bean。 |
| `issuer` | `luohua` | 期望的 token 签发者。 |

`LuohuaSSO.Issue(subject, tenant, authorities, ttl)` 铸造 token(供测试/examples/basic/security_gin.go);
`Validate` 直接接入各族的 `Authenticate` / `Authorize` 安全壳。自带 OIDC/JWT 验签?
提供你自己的 `security.TokenValidator` 即可——luohua 从不特判自己的实现。

### 错误词表 — `spring.luohua.i18n.*`

| 键 | 默认 | 含义 |
| --- | --- | --- |
| `default-locale` | `zh` | 词表兜底语言。 |

luohua 一套词表以 `i18n.MessageSource` 默认提供,`OnMissingBean` 让步——app 自带即覆盖。

### 标准缓存 — `luohua`

luohua 以统一公司名 `luohua` 提供一个进程内、带 TTL 的 `cache.Cache` bean：

```go
Cache *cache.Cache `autowire:"luohua"`
```

该 bean 无配置门控：无人注入即不实例化。

## 治理

luohua 刻意**不造自己的治理引擎** —— 出站调用已走治理 starter 注册的 `resilience.Manager` /
`fault.Manager` bean、挂在单一治理权威下;没有自研后端的公司应骑官方引擎、按舰队钉默认策略。
写在治理规则文档里即可(见 cloud/governance/controlplane/source 的 USAGE_CN.md):

```properties
spring.governance.client.resilience.services[0].service=orders
spring.governance.client.resilience.services[0].timeout=500ms
spring.governance.client.resilience.services[0].retry.max-retries=2
```

框架只有一个出站引擎，由 manager 自己持有，没有可选的后端 bean。
需要自有保护的公司在 manager 上组合一个链节点即可，和其它 client 层一样。

## 如何启用

任何 `spring.luohua.*` 键都会装配该模块；没有总开关,删掉配置键即关闭。按名选用的几处
(balancer 工厂、`luohua` cache bean、`luohua` propagator)始终注册,只在被点名时起作用。
能力组合既有 starter，且 `OnMissingBean` 让步——app 显式给 bean/键即覆盖，luohua 不与公司 bean 争抢。

## 你保留的自定义位

luohua 碰到的每个东西都可覆盖：压测头由 `spring.luohua.propagate.load-test-header` 配置键指定（经 `traffic.Propagator` bean 生效）；propagator 列表是配置；它露出的上下文字段
不可能与别人冲突——因为 luohua **根本不占用**全局的 `log.FieldsFromContext` 槽位，而是在抽取头的那一刻
就把它们挂到了请求 context 上。你自己装的钩子若存在，完全不受影响。

## 完整基线（`app.properties`）

一个服务**空白导入 `starter-luohua` 和 `starter-otel`**（otel starter 拥有 Tracer/Meter provider 与上面组合成的
propagator），再用一块配置武装整个基线：

```properties
# otel：离线不需要 exporter，但要传播 trace + luohua 的 header
spring.observability.trace.exporter=none
spring.observability.metrics.enable=false
spring.observability.trace.propagator=w3c,luohua

# luohua 基线
spring.luohua.identity.secret=replace-me
spring.luohua.identity.issuer=luohua
spring.luohua.i18n.default-locale=zh
spring.luohua.propagate.load-test-header=X-Luohua-LoadTest
spring.luohua.propagate.headers=X-Tenant,X-User
spring.luohua.observability.fields=X-Tenant
```

`spring.luohua.propagate.headers` 指定 `luohua` propagator 携带的业务 header（它只有在
`spring.observability.trace.propagator` 里出现 `luohua` 时才生效）；
`spring.luohua.observability.fields` 指定其中哪些还会露在抽取点之下的每个 span 上。
