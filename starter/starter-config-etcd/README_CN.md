# starter-config-etcd

[English](README.md) | [中文](README_CN.md)

> **支持级别：Tier 1** —— 已在 etcd 3.5 上由真实后端冒烟验证。见[控制面支持矩阵](../SUPPORT_CN.md)。


`starter-config-etcd` 基于 go.etcd.io/etcd/client/v3，将 [etcd](https://etcd.io/)
接入为 Go-Spring 的**远程配置中心**。空导入该包即注册一个 `etcd` 配置 Provider：
启动时从 etcd 集群拉取应用配置，并在运行时热更新——无需重启。

本 starter 只承担配置中心角色。服务发现（etcd naming）是独立能力，此处不提供。

## 安装

```bash
go get go-spring.org/starter-config-etcd
```

## 快速开始

### 1. 引入包

```go
import _ "go-spring.org/starter-config-etcd"
```

### 2. 从 etcd 导入配置

在配置文件中使用 Provider 语法声明导入
`[optional:]etcd:<host>:<port>/<key>?<query>`：

```properties
spring.config.import=optional:etcd:127.0.0.1:2379/gs-config-demo?format=properties
```

完整的共享 `Settings`（集群 `endpoints` 列表、`tls.*`、`dial-timeout` 等）从固定的
`spring.config.etcd.*` 属性平铺绑定；存在该块时
import URL 只写 key：

```properties
spring.config.etcd.endpoints=10.0.0.1:2379,10.0.0.2:2379
spring.config.etcd.tls.enabled=true
spring.config.etcd.tls.ca-file=/etc/certs/ca.pem
spring.config.import=optional:etcd:gs-config-demo?format=properties
```

该条 import 的显式查询参数（如 `dialTimeout`）仍会覆盖绑定的字段；每种后端只有一套连接配置。

查询参数：

| 参数           | 默认值                     | 说明                                              |
|----------------|----------------------------|---------------------------------------------------|
| `format`       | key 扩展名，否则 `properties` | 内容格式：`properties`/`yaml`/`toml`/`json`     |
| `username`     | （空）                     | 鉴权用户名                                        |
| `password`     | （空）                     | 鉴权密码                                          |
| `dialTimeout` | `5s`                       | 客户端拨号超时                                    |

加上 `optional:` 前缀后，即使 key 尚不存在应用也能正常启动；写入后其值会被
自动补全。

### 3. 绑定动态字段

将导入的配置项绑定到 `gs.Dync[T]` 字段即可实现实时更新：

```go
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}
```

etcd key 变更时，Provider 的 watcher 会触发一次应用属性刷新，所有绑定的
`gs.Dync` 字段都会被原子更新。完整的“发布 -> 热更新”流程参见
[examples/basic/](examples/basic/main.go)。

## 工作原理

- 启动时，`spring.config.import` 会调用 `etcd` Provider：它从 source 串自建 clientv3、
  读取 key，并对该 key 安装一个 `etcd Watch`。
- key 变更会推送一次 watch 事件，其回调直接调用框架的进程级门面
  `gs.RefreshProperties(ctx)`：重新加载所有配置源（重跑本 Provider），并通过两阶段
  原子提交重新绑定所有 `gs.Dync` 字段。

## 设计要点

**Provider 必须自建 client。** Provider 运行在属性刷新阶段，早于任何 bean 存在，
拿不到注入的连接——只能从 import 串自己构造 clientv3。客户端按
`(endpoint, username, password)` 元组缓存；由于每次刷新都会重跑 Provider，
不缓存的话每轮都会泄漏一个 client 及其后台 goroutine。

**先读 key 拿到版本号，再以它为种子装 watcher。** 读取拿到 revision，watch 从它
续上，读与注册之间的变更不会漏掉；不论读的结果如何都注册，因此 `optional:` 导入的
key 即使尚不存在也能热加载：首次 PUT 会触发一次刷新取到新值。

**一个 import 一个 key，不做前缀 watch。** 一条 import 指向持有单个配置文档的
单个 key；多 key 扇出交给应用自己组织。这让心智模型与 Consul、Nacos 配置
Provider 完全一致。

**在同一个 starter 里做 discovery——否决。** etcd 能同时承担两种角色，但配置与
服务发现位于不同层。按角色拆分（对齐 Spring Cloud Alibaba）让模块依赖图更干净；
etcd naming 属于独立的 starter。

### 日志 tag

本模块的运行期日志使用 tag `_app_config_etcd`（etcd 配置源）。如需与主日志分开单独调整，可为该 tag 绑定独立的 logger：

```properties
logger.config_etcd.type=Logger
logger.config_etcd.level=WARN
logger.config_etcd.tag=_app_config_etcd
```

完整参考（逐 key 语义、装配时序、故障演练）见 [USAGE_CN.md](USAGE_CN.md)。
