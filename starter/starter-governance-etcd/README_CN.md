# starter-governance-etcd

[English](README.md) | [中文](README_CN.md)

`starter-governance-etcd` 是治理规则源家族中的 etcd 成员。它 watch 一个 etcd key，
key 中存放端点选择文档（`loadbalance.Settings`），每次变更都通过
[`cloud/governance/capability/source`](../../cloud/governance/capability/source)
的两方法 `source.Source` 契约推送给选择中心。

空 import 在配置 `source.etcd.*` 之前是惰性的；配置后注册一个
`source.Source[loadbalance.Settings]` bean。文档变更只刷新端点选择，不会重新绑定应用自身配置。

## 为什么与 starter-config-etcd 分开

两者都访问 etcd，但角色不同，不能合并：

* 治理文档属于**治理自己**，不是应用配置导入。开启治理绝不能触发全应用属性刷新，开启远程配置也不能顺带武装治理。
* [`starter-config-etcd`](../starter-config-etcd/README.md) 负责
  `spring.config.import` 远程配置：变更会重读并重新绑定整个应用。本模块负责选择规则：key 变更只刷新选择 root。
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

starter 会链接 loadbalance 控制面 root；配置后注册 `source.Source` bean，从而武装该 root 的中心。

### 2. 配置 source

```properties
source.etcd.endpoints=127.0.0.1:2379
source.etcd.key=/app/governance.yaml
```

`endpoints` 和 `key` 必填；认证、超时、TLS、格式走默认值（见[配置项](#配置项)）。

### 3. 向 key 发布选择文档

key 中放 `loadbalance.Settings`。根部的 `balancer` 是所有服务的默认值，`services`
是按服务的覆盖（`service` 与客户端注册的 label 精确匹配）：

```yaml
balancer: round_robin
request-failures: 5
services:
  - service: redis:cache
    balancer: consistent_hash
    consistent-hash-replicas: 200
```

`balancer` 为空时回退到 round-robin；不绑定任何 key 的文档是合法的，表示"什么都不配置"。

### 4. 运行

启动时初始 `Get` 会填充快照，因此 key 必须在应用启动前存在；缺失或无法解析的文档会让启动失败。
之后 key 上的每次 PUT 都会推送到中心，无需重启。

接入 `starter-actuator` 后，可通过管理端口观察：

```bash
curl :9370/governance
# {"roots":[{"root":"loadbalance","source":"etcd:/app/governance.yaml",
#            "applied":"42","seen":"42","state":"ready","at":"..."}]}
```

## 配置项

全部位于 `source.etcd` 下（精确匹配）：

| Key | 默认值 | 说明 |
|-----|--------|------|
| `endpoints` | （必填） | etcd 节点，单个地址或逗号分隔列表 |
| `key` | （必填） | 存放选择文档的 KV key |
| `username` | `""` | etcd 认证用户名；空表示不认证 |
| `password` | `""` | etcd 认证密码 |
| `dial-timeout` | `5s` | 初始拨号超时 |
| `tls.*` | 关闭 | 可选传输层 TLS（starter-etcd 的共享配置块） |
| `format` | key 扩展名，否则 `properties` | 文档格式覆盖 |

## 延伸阅读

[USAGE_CN.md](USAGE_CN.md) — 完整示例、推送路径、故障演练和逐项配置说明。
