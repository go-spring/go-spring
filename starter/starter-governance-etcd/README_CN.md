# starter-governance-etcd

[English](README.md) | [中文](README_CN.md)

> **支持级别：Tier 1** —— 已在 etcd 3.5 上由真实后端冒烟验证。见[控制面支持矩阵](../SUPPORT_CN.md)。


`starter-governance-etcd` 是治理规则源家族中的 etcd 成员。一个部署只有一套传输 ——
一个 etcd client、一个 `backend` —— 但每个控制面根各自寻址自己的文档。每个配置了的根
都会得到一个 `source.Source` 实例，watch 自己的 etcd key，变更通过
[`cloud/governance/capability/source`](../../cloud/governance/capability/source)
的两方法 `source.Source` 契约推送给该根的中心。

根与文档类型是固定词汇：

| 根 | 文档类型 |
|----|----------|
| `loadbalance` | `loadbalance.Settings` |
| `timeoutretry` | `resilience.TimeoutRetrySettings` |
| `ratelimit` | `resilience.RateLimitSettings` |
| `circuitbreaker` | `resilience.BreakerSettings` |
| `admission` | `admission.Settings` |
| `fault` | `fault.Document` |

空 import 在配置 `spring.governance.source` 之前是惰性的；配置后为 `key` 表里出现的每个根
注册一个 `source.Source[T]` bean。文档变更只刷新对应根，不会重新绑定应用自身配置。

## 为什么与 starter-config-etcd 分开

两者都访问 etcd，但角色不同，不能合并：

* 治理文档属于**治理自己**，不是应用配置导入。开启治理绝不能触发全应用属性刷新，开启远程配置也不能顺带武装治理。
* [`starter-config-etcd`](../starter-config-etcd/README.md) 负责
  `spring.config.import` 远程配置：变更会重读并重新绑定整个应用。本模块负责规则源：某个 key 变更只刷新它的根。
* 分开后 source 独占自己的 client，可以独立于配置导入的 bootstrap client 做观测。

## 安装

```bash
go get go-spring.org/starter-governance-etcd
```

## 快速开始

### 1. 引入 starter

```go
import _ "go-spring.org/starter-governance-etcd"
```

starter 会链接全部控制面根；配置后为 `spring.governance.source.key` 里出现的每个根注册
`source.Source[T]`，从而武装该根的中心。

### 2. 配置 source

```properties
spring.governance.source.backend=etcd
spring.governance.source.endpoints=127.0.0.1:2379
spring.governance.source.app-name=order
```

`backend`、`endpoints` 必填；认证、超时、TLS、格式走默认值（见[配置项](#配置项)）。

每个根的文档地址默认为 `/<app-name>/governance/<root>.yaml`；显式写
`spring.governance.source.key.<root>` 时覆盖默认。默认推导出的 key 缺失时该根保持未配置、不会让启动失败；
显式配置的 key 缺失则启动失败。

### 3. 向每个根的 key 发布它自己的文档

`loadbalance` 的 key 里放 `loadbalance.Settings`。根部的 `balancer` 是所有服务的默认值，
`services` 是按服务的覆盖（`service` 与客户端注册的 label 精确匹配）：

```yaml
balancer: round_robin
request-failures: 5
services:
  - service: redis:cache
    balancer: consistent_hash
    consistent-hash-replicas: 200
```

文档不带能力前缀：`key` 表里的地址已经标识了根，文档内容就是该根自己的配置。

`consistent_hash` 与 `zone-aware` 的路由输入来自调用方而不是这份文档：应用在调用前用
`chain.WithOptions(ctx, chain.Options{HashKey: k})` 绑定亲和 key、或用 `chain.Options{Zone: z}`
绑定 zone，负载均衡 executor 每轮读取它。starter 不会替调用方派生 key。没有绑 key 时
`consistent_hash` 退化为 round_robin，没有绑 zone 时 `zone-aware` 直通给底层策略。

### 4. 运行

启动时每个根各做一次初始 `Get` 填充快照。显式配置的 key 必须存在——缺失或无法解析的文档会让启动失败；
由 `app-name` 推导出的 key 允许缺失，该根保持未配置（watch 仍会在文档后续出现时接管）。之后 key 上的每次 PUT
都会推送到对应的中心，无需重启。

接入 `starter-actuator` 后，可通过管理端口观察：

```bash
curl :9370/governance
# {"roots":[{"root":"loadbalance","source":"etcd:/order/governance/loadbalance.yaml",
#            "applied":"42","seen":"42","state":"ready","at":"..."}]}
```

## 配置项

传输块位于 `spring.governance.source` 下（精确匹配）：

| Key | 默认值 | 说明 |
|-----|--------|------|
| `backend` | （必填） | 必须为 `etcd`；其他值让本 starter 让位 |
| `endpoints` | （必填） | etcd 节点，单个地址或逗号分隔列表 |
| `app-name` | `""` | 应用身份，用于推导各根的默认 key；任一根没有显式条目时必填 |
| `username` | `""` | etcd 认证用户名；空表示不认证 |
| `password` | `""` | etcd 认证密码 |
| `dial-timeout` | `5s` | 初始拨号超时 |
| `tls.*` | 关闭 | 可选传输层 TLS（starter-etcd 的共享配置块） |
| `format` | key 扩展名，否则 `properties` | 文档格式覆盖，所有根共用 |

定位表位于 `spring.governance.source.key` 下：

| Key | 默认值 | 说明 |
|-----|--------|------|
| `loadbalance` / `timeoutretry` / `ratelimit` / `circuitbreaker` / `admission` / `fault` | `/<app-name>/governance/<root>.yaml` | 该根文档所在的 etcd key；显式条目覆盖默认 key |

## 延伸阅读

[USAGE_CN.md](USAGE_CN.md) — 完整示例、推送路径、故障演练和逐项配置说明。
