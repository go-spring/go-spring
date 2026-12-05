# starter-governance-nacos

[English](README.md) | [中文](README_CN.md)

`starter-governance-nacos` 是治理规则源家族中的 Nacos 成员。它 watch 一个 Nacos dataId，
dataId 中存放端点选择文档（`loadbalance.Settings`），每次变更都通过
[`cloud/governance/capability/source`](../../cloud/governance/capability/source)
的两方法 `source.Source` 契约推送给选择中心。

空 import 在配置 `source.nacos.*` 之前是惰性的；配置后注册一个
`source.Source[loadbalance.Settings]` bean。文档变更只刷新端点选择，不会重新绑定应用自身配置。

## 为什么与 starter-config-nacos 分开

两者都访问 Nacos，但角色不同，不能合并：

* 治理文档属于**治理自己**，不是应用配置导入。开启治理绝不能触发全应用属性刷新，开启远程配置也不能顺带武装治理。
* [`starter-config-nacos`](../starter-config-nacos/README.md) 负责
  `spring.config.import` 远程配置：变更会重读并重新绑定整个应用。本模块负责选择规则：dataId 变更只刷新选择 root。
* 分开后 source 独占自己的 client，可以独立于配置导入的 bootstrap client 做观测。

## 安装

```bash
go get go-spring.org/starter-governance-nacos
```

## 快速开始

### 1. 引入 starter

```go
import _ "go-spring.org/starter-governance-nacos"
```

starter 会链接 loadbalance 控制面 root；配置后注册 `source.Source` bean，从而武装该 root 的中心。

### 2. 配置 source

```properties
source.nacos.server=127.0.0.1:8848
source.nacos.data-id=governance.yaml
```

`server` 和 `data-id` 必填；group、namespace、认证、超时、格式走默认值（见[配置项](#配置项)）。

### 3. 向 dataId 发布选择文档

dataId 中放 `loadbalance.Settings`。根部的 `balancer` 是所有服务的默认值，`services`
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

启动时初始 `GetConfig` 会填充快照，因此 dataId 必须在应用启动前存在；缺失或无法解析的文档会让启动失败。
之后每次发布都会推送到中心，无需重启。

接入 `starter-actuator` 后，可通过管理端口观察：

```bash
curl :9370/governance
# {"roots":[{"root":"loadbalance","source":"nacos:DEFAULT_GROUP/governance.yaml",
#            "applied":"a1b2c3d4e5f6","seen":"a1b2c3d4e5f6","state":"ready","at":"..."}]}
```

## 配置项

全部位于 `source.nacos` 下（精确匹配）：

| Key | 默认值 | 说明 |
|-----|--------|------|
| `server` | （必填） | Nacos 节点，单个地址或逗号分隔列表 |
| `data-id` | （必填） | 存放选择文档的 dataId |
| `group` | `DEFAULT_GROUP` | 定位 dataId 的 group |
| `namespace` | `""` | namespace id；空表示 `public` |
| `username` / `password` | `""` | Nacos 认证；空表示匿名 |
| `timeout` | `5s` | 每次 Nacos API 调用上限 |
| `scheme` / `context-path` / `grpc-port` | SDK 默认 | 网关/反向代理下的服务端选项 |
| `format` | dataId 扩展名，否则 `properties` | 文档格式覆盖 |

## 延伸阅读

[USAGE_CN.md](USAGE_CN.md) — 完整示例、推送路径、故障演练和逐项配置说明。
