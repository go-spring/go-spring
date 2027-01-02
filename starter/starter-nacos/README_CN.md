# starter-nacos

[English](README.md) | [中文](README_CN.md)

`starter-nacos` 是 Nacos 能力的**共享适配层**，只供
`starter-config-nacos` / `starter-discovery-nacos` / `starter-governance-nacos`
三个能力 starter 复用。**业务应用不要直接依赖本模块**，依赖所需的能力 starter 即可。

它是 *component* starter，不是叶子 starter：

- **没有 `init()`、不注册任何 bean** —— 被 import 时不产生任何副作用；
- 只拥有 Nacos 服务端连接配置块（[`Settings`](config.go)）的唯一定义，以及由它构造
  SDK config / naming 客户端的唯一实现（[`ClientParam`](client.go)，以及
  [`NewConfigClient`](client.go) / [`NewNamingClient`](client.go) 返回我们自己的
  [`ConfigClient`](client.go) / [`NamingClient`](client.go) 封装：方法集覆盖实际用到的
  SDK 面与启动探活）；
- 各能力 starter 匿名嵌入 `Settings`（键保持扁平，完整清单见[连接配置](#连接配置)），
  在自己的构造函数里调构造器，客户端仍由各自持有并关闭。

## 连接配置

能力 starter 匿名嵌入 `Settings`，因此以下键在各自前缀下**平铺**绑定
（如 `spring.discovery.main.<key>`）。默认值只在"省略即合法"时设置。

| 键 | 默认值 | 说明 |
|---|---|---|
| `server` | （必填） | Nacos 地址：单个 `host:port`，或逗号分隔的集群列表（Go-Spring 对 `[]string` 字段的列表绑定，逐项 trim）。 |
| `namespace` | （空，即 public） | 命名空间 id。 |
| `username` / `password` | （空） | 鉴权凭据；匿名服务端留空。 |
| `timeout` | `5s` | 单次调用超时，含启动探测（`ping=true` 时）。SDK 说毫秒，键保持 duration，与全框架其他超时一致。 |
| `scheme` | （空，SDK 默认 `http`） | 服务端协议；走 HTTPS 或统一 scheme 时设置。 |
| `context-path` | （空，SDK 默认 `/nacos`） | 服务端上下文路径；反代/网关改写路径时设置。 |
| `grpc-port` | `0`（SDK 默认服务端端口 + 1000） | 服务端 gRPC 端口；端口映射不一致时设置。 |
| `log-dir` | （空，SDK 默认进程工作目录下 `./log`） | SDK 自身日志目录；容器里工作目录可能只读。 |
| `cache-dir` | （空，SDK 默认进程工作目录下 `./cache`） | SDK 快照缓存目录。已关闭 SDK 读配置失败时的快照回退，服务端不可达直接报错，不会用本地旧内容。 |
| `log-level` | （空，即 `info`） | `debug` / `info` / `warn` / `error`；非法值在构造客户端时报错。 |
| `tls.*` | 关闭 | 共享 TLS 块（`enabled` / `ca-file` / `cert-file` / `key-file` / `insecure-skip-verify` / `server-name`）。 |

`server` 缺失或为空时在**绑定期**报错（`expr:"len($) > 0"`，fail-loud，不会静默连 localhost）。

## 边界：不承载治理与可观测

本适配层只回答"连哪个 Nacos、怎么连"，不承载治理（重试 / 限流 / 熔断 / 放火）与可观测
插桩：

- 这些调用打向配置中心 / 注册中心本身，不是对业务服务的数据面调用，没有治理链所需的
  Service 身份；
- 语义只在能力层可见（注册、注销、解析、启动探活），因此可观测由能力层按语义事件埋点
  （如 `starter-discovery-nacos` 的 `discovery.Observer` / `registration.Observer`），
  不在这一层产出通用 RPC 指标；
- 连接行为（`timeout`、`tls.*` 等）是**启动期静态配置**，运行期不变；运行期变化的
  只有被同步的内容（配置值、规则文档、实例列表）。

方法集把 ctx 显式出来，正是为将来可能出现的拦截器留缝；在那之前，这一层保持无状态、
不埋点、不做策略。

## 在能力 starter 中的用法

```go
import (
	"context"

	"go-spring.org/starter-nacos"
)

type nacosConfig struct {
	StarterNacos.Settings                          // 连接键平铺，见上表
	Group string `value:"${group:=DEFAULT_GROUP}"` // 能力策略留在本地
	Ping  bool   `value:"${ping:=false}"`
}

cli, err := StarterNacos.NewNamingClient(c.Settings)
if err != nil {
	return err
}
defer cli.Close() // 客户端由能力 starter 持有并关闭

if c.Ping {
	if err := cli.Probe(context.Background(), c.Namespace, c.Group); err != nil {
		return err
	}
}
```


## 给维护者：新增一个 Nacos 能力 starter

1. 能力配置匿名嵌入 `Settings`；dataId、group、cluster、`ping` / `health` 开关等能力策略
   留在能力自己的结构体里。
2. 在构造函数里调用 `NewConfigClient` / `NewNamingClient`；客户端由能力 starter 持有，
   并在 bean 的 Destroy 里关闭。
3. `ping` 开启时用 `Probe(ctx, namespace, group)` 做启动探测——它直连、不走治理。
4. 需要新的**连接级**旋钮（地址、超时、TLS、SDK 文件位置等）时，加到 `Settings` +
   `ClientParam`，所有 Nacos 能力自动受益；不要在这里加能力语义。
5. 注册 / 解析等**语义**可观测在能力层埋点（参考 `starter-discovery-nacos` 的
   Observer），本层不埋点、不加拦截器。

## 可运行示例

各能力 starter 自带 example（真实 Nacos 的冒烟）：

- [starter-config-nacos/examples/basic/go.sum](../starter-config-nacos/examples/basic/go.sum)
- [starter-discovery-nacos/examples/basic/README.md](../starter-discovery-nacos/examples/basic/README.md)
- [starter-governance-nacos/examples/basic/main.go](../starter-governance-nacos/examples/basic/main.go)
