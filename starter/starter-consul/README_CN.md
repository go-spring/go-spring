# starter-consul

[English](README.md) | [中文](README_CN.md)

`starter-consul` 是 Consul 能力的**共享适配层**，只供 `starter-config-consul` /
`starter-discovery-consul` / `starter-lock-consul` 三个能力 starter 复用。
**业务应用不要直接依赖本模块**，依赖所需的能力 starter 即可。

它是 *component* starter，不是叶子 starter：

- **没有 `init()`、不注册任何 bean** —— 被 import 时不产生任何副作用；
- 只拥有 Consul agent 连接配置块（[`Settings`](config.go)）的唯一定义，以及由它构造
  `api.Client` 的唯一实现（[`ClientParam`](client.go) 把配置块翻译成 SDK 的
  `api.Config`；[`New`](client.go) 返回我们自己的 [`Client`](client.go) 封装：
  方法集覆盖实际用到的 SDK 面与启动探活，ctx 显式，便于以后套拦截）；
- 各能力 starter 匿名嵌入 `Settings`（键保持扁平，完整清单见[连接配置](#连接配置)），
  在自己的构造函数里调 `New`，客户端仍由各自持有。

scheme 规则也统一在共享层：`tls.enabled=true` 在未显式指定非 http scheme 时隐含
`https`，避免"开了 TLS 却仍走明文"的静默错误。

## 连接配置

能力 starter 匿名嵌入 `Settings`，因此以下键在各自前缀下**平铺**绑定
（如 `spring.discovery.main.<key>`）。默认值只在"省略即合法"时设置。

| 键 | 默认值 | 说明 |
|---|---|---|
| `address` | （必填） | agent 地址：`host:port`（如 `127.0.0.1:8500`），或完整的 `scheme://host:port[/prefix]`——SDK 会拆出 scheme，路径段成为反代前缀。 |
| `scheme` | `http` | `http` / `https`；`tls.enabled=true` 且 scheme 为 `http` 时隐含 `https`。非法值在**绑定期**报错（`expr:"$ in ['http', 'https']"`）。 |
| `token` | （空） | ACL token；无 ACL 留空。 |
| `datacenter` | （空，即 agent 所在 dc） | 请求目标数据中心。 |
| `namespace` | （空） | Consul Enterprise 命名空间。 |
| `tls.*` | 关闭 | 共享 TLS 块（`enabled` / `ca-file` / `cert-file` / `key-file` / `insecure-skip-verify` / `server-name`）；按 IP 拨号时用 `server-name` 覆盖证书校验的主机名。 |

探活与健康开关（`ping` / `ping-timeout` / `health`）不在 `Settings` 里：它们是能力策略，
由各能力 starter 在自己的 `Config` 里声明，与 TTL、key 前缀同层；绑定后的键名不变
（`spring.<能力>.<实例>.ping` 等）。

`address` 缺失或为空时在**绑定期**报错（`expr:"$ != ''"`，fail-loud，不会静默连
SDK 自己的 `127.0.0.1:8500` 默认值）。

Consul SDK 没有连接生命周期——`api.Client` 是无状态的 HTTP 客户端，因此本层没有
`Close`；能力 starter 持有它即可，无需在 Destroy 里释放。

## 边界：不承载治理与可观测

本适配层只回答"连哪个 agent、怎么连"，不承载治理（重试 / 限流 / 熔断 / 放火）与可观测
插桩：

- 这些调用打向配置中心 / 注册中心本身，不是对业务服务的数据面调用，没有治理链所需的
  Service 身份；
- 语义只在能力层可见（注册、注销、解析、启动探活），因此可观测由能力层按语义事件埋点，
  不在这一层产出通用 RPC 指标；
- 连接行为（`scheme`、`tls.*` 等）是**启动期静态配置**，运行期不变；运行期变化的
  只有被同步的内容（配置值、实例列表）。

SDK 通过 `QueryOptions` 携带 ctx，本层把它提到显式参数，正是为将来可能出现的拦截器
留缝；在那之前，这一层保持无状态、不埋点、不做策略。

## 在能力 starter 中的用法

```go
import (
	"context"

	"go-spring.org/starter-consul"
)

type consulConfig struct {
	StarterConsul.Settings                          // 连接键平铺，见上表
	TTL  time.Duration `value:"${ttl:=30s}"`        // 能力策略留在本地
	Ping        bool          `value:"${ping:=false}"`
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`
	Health      bool          `value:"${health:=true}"`
}

cli, err := StarterConsul.New(c.Settings)
if err != nil {
	return err
}

if c.Ping {
	pctx, cancel := context.WithTimeout(context.Background(), c.PingTimeout)
	defer cancel()
	if err := cli.Probe(pctx); err != nil {
		return err
	}
}
```

## 给维护者：新增一个 Consul 能力 starter

1. 能力配置匿名嵌入 `Settings`；session TTL、健康检查间隔、key 前缀以及 `ping` /
   `ping-timeout` / `health` 探活开关等能力策略都留在能力自己的结构体里。
2. 在构造函数里调用 `New`；客户端由能力 starter 持有（SDK 无连接生命周期，无需关闭）。
3. `ping` 开启时用 `Probe(ctx)` 做启动探测——它列一次 catalog，顺带验证 token 与 TLS
   材料，直连、不走治理。`Probe` 不自带超时：预算由调用方经 ctx 下发，取自能力自己的
   `ping-timeout` 键——所有带 `ping` 的 starter 都遵循这一惯例。
4. 需要新的**连接级**旋钮（地址、超时、TLS 等）时，加到 `Settings` + `ClientParam`，
   所有 Consul 能力自动受益；不要在这里加能力语义。
5. 注册 / 解析等**语义**可观测在能力层埋点，本层不埋点、不加拦截器。

## 可运行示例

各能力 starter 自带 example（真实 Consul 的冒烟）：

- [starter-config-consul/examples/basic/](../starter-config-consul/examples/basic/)
- [starter-discovery-consul/examples/basic/conf/app.properties](../starter-discovery-consul/examples/basic/conf/app.properties)
- [starter-lock-consul/examples/basic/conf/app.properties](../starter-lock-consul/examples/basic/conf/app.properties)
