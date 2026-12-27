# starter-config-nacos

[English](README.md) | [中文](README_CN.md)

> **支持级别：Tier 1** —— 已在 Nacos 2.4.3 / 3.2.2 及 Polaris（Nacos 协议兼容）上由真实后端冒烟验证。见[控制面支持矩阵](../SUPPORT_CN.md)。


`starter-config-nacos` 基于 github.com/nacos-group/nacos-sdk-go/v2，将
[Nacos](https://nacos.io/) 接入为 Go-Spring 的**远程配置中心**。空导入该包即注册一个
`nacos` 配置 Provider：启动时直接从 Nacos 配置中心拉取应用配置，并在运行时热更新——
无需重启。

本 starter 只承担配置中心角色。服务发现（Nacos naming）是独立能力，此处不提供。

## 安装

```bash
go get go-spring.org/starter-config-nacos
```

## 快速开始

### 1. 引入包

```go
import _ "go-spring.org/starter-config-nacos"
```

### 2. 从 Nacos 导入配置

在配置文件中使用 Provider 语法声明导入
`[optional:]nacos:<host>:<port>[,<host>:<port>...]/<dataId>?<query>`：

```properties
spring.config.import=optional:nacos:127.0.0.1:8848/gs-config-demo?group=DEFAULT_GROUP&format=properties
```

完整的共享 `Settings`（集群 `server` 列表、`tls.*`、`scheme`、`context-path`、
`grpc-port`、SDK 日志/缓存目录等）从固定的 `spring.config.nacos.*` 属性平铺绑定；
存在该块时 import URL 只写 dataId：

```properties
spring.config.nacos.server=10.0.0.1:8848,10.0.0.2:8848
spring.config.nacos.tls.enabled=true
spring.config.nacos.tls.ca-file=/etc/certs/ca.pem
spring.config.import=optional:nacos:gs-config-demo?group=DEFAULT_GROUP
```

该条 import 的显式查询参数（如 `namespace`）仍会覆盖绑定的字段；每种后端只有一套连接配置。

查询参数：

| 参数         | 默认值           | 说明                                     |
|--------------|------------------|------------------------------------------|
| `group`      | `DEFAULT_GROUP`  | Nacos 配置分组                           |
| `namespace`  | （public）       | 命名空间 id                              |
| `format`     | data id 后缀，否则 `properties` | 内容格式：`properties`/`yaml`/`toml`/`json` |
| `username`   | （空）           | 鉴权用户名                               |
| `password`   | （空）           | 鉴权密码                                 |
| `timeoutMs` | `5000`           | 单次调用超时（毫秒）                     |
| `retryMs`   | `2000`           | 监听安装失败后的重试间隔（毫秒），同时用于报警节流 |

host 部分可写逗号分隔的集群地址列表（如 `nacos:10.0.0.1:8848,10.0.0.2:8848/app.yaml`），
与 `server` 属性键的单值/逗号列表是同一套写法。

加上 `optional:` 前缀后，即使 data id 尚不存在应用也能正常启动；发布后其值会被自动补全。

### 3. 绑定动态字段

将导入的配置项绑定到 `gs.Dync[T]` 字段即可实现实时更新：

```go
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}
```

远程配置变更时，Provider 的变更监听器会触发一次应用属性刷新，所有绑定的 `gs.Dync`
字段都会被原子更新。完整的“发布 → 热更新”流程参见
[examples/basic/](examples/basic/main.go)。

## 工作原理

- 启动时，`spring.config.import` 会调用 `nacos` Provider：它从 source 串自建配置客户端、
  拉取 data id，并注册变更监听器。
- 远端变更触发监听器，其回调直接调用框架的进程级门面 `gs.RefreshProperties(ctx)`：
  重新加载所有配置源（重跑本 Provider），并通过两阶段原子提交重新绑定所有
  `gs.Dync` 字段。

## 设计要点

**引导期基础设施，而非 bean。** provider 运行在属性刷新阶段，早于任何 bean 存在，因此它从 import 字符串自建 Nacos SDK client，而不是通过注入获得。client 按连接元组缓存，重复刷新不会泄漏 client 及其后台 gRPC 连接；远端变更经进程级门面 `gs.RefreshProperties(ctx)` 触达容器，完全不走 bean 装配。

**只做配置中心是有意为之。** Nacos config 与 Nacos naming 位于不同层，因此本 starter 只承担配置中心角色——对齐 Spring Cloud Alibaba 的 `nacos-config` / `nacos-discovery` 拆分。

### 治理与可观测边界

本 starter 的 Nacos 客户端是**引导期基础设施**：它早于容器存在，也早于任何 bean 可被注入，
因此有意不接治理链（重试 / 限流 / 熔断 / 放火），共享适配层 `starter-nacos` 也不埋点。

- **治理不适用。** 这些调用打向配置中心本身，不是对业务服务的数据面调用，治理链的 Service
  身份与规则匹配无从谈起；SDK 自身已带超时与监听重连。
- **可观测只在日志。** 运行期日志走 tag `_app_config_nacos`。需要带插桩客户端的消费者自建
  客户端——[starter-governance-nacos](../starter-governance-nacos) 就是按这个方式独占自己的
  客户端；不要往本层加拦截器。
- **连接参数是静态配置。** `timeoutMs`、`retryMs` 在启动期从 import 串解析后固定，运行期
  不变；运行期唯一动态的是 dataId 的内容（触发属性刷新），不是连接行为。`retryMs` 只安排
  监听安装失败后的重试节奏并节流报警，不改变单次调用超时。

### 日志 tag

本模块的运行期日志使用 tag `_app_config_nacos`（nacos 配置源）。如需与主日志分开单独调整，可为该 tag 绑定独立的 logger：

```properties
logger.config_nacos.type=Logger
logger.config_nacos.level=WARN
logger.config_nacos.tag=_app_config_nacos
```

完整参考（逐 key 语义、装配时序、故障演练）见 [USAGE_CN.md](USAGE_CN.md)。
