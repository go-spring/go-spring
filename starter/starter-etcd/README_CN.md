# starter-etcd

[English](README.md) | [中文](README_CN.md)

`starter-etcd` 是 etcd 能力的**共享适配层**，只供 `starter-config-etcd` /
`starter-discovery-etcd` / `starter-governance-etcd` / `starter-lock-etcd` 四个
能力 starter 复用。**业务应用不要直接依赖本模块**，依赖所需的能力 starter 即可。

它是 *component* starter，不是叶子 starter：

- **没有 `init()`、不注册任何 bean** —— 被 import 时不产生任何副作用；
- 只拥有 etcd 连接配置块（[`Settings`](config.go)）的唯一定义，以及由它构造
  `clientv3.Client` 的唯一实现（[`ClientParam`](client.go) 把配置块翻译成 SDK 的
  `clientv3.Config`；[`New`](client.go) 返回我们自己的 [`Client`](client.go) 封装：
  方法集覆盖实际用到的 SDK 面与启动探活）；
- 各能力 starter 匿名嵌入 `Settings`（键保持扁平，完整清单见[连接配置](#连接配置)），
  在自己的构造函数里调 `New`，客户端仍由各自持有并关闭。

## 连接配置

能力 starter 匿名嵌入 `Settings`，因此以下键在各自前缀下**平铺**绑定
（如 `spring.discovery.main.<key>`）。默认值只在"省略即合法"时设置。

| 键 | 默认值 | 说明 |
|---|---|---|
| `endpoints` | （必填） | etcd 节点地址：单个 `host:port`，或逗号分隔的集群列表（Go-Spring 对 `[]string` 字段的列表绑定，逐项 trim）。 |
| `username` / `password` | （空） | 鉴权凭据；匿名集群留空。 |
| `dial-timeout` | `5s` | 建连超时。键名沿用 SDK 原生的 `DialTimeout`；不是探活预算（启动探测的预算见各能力 `Config` 的 `ping-timeout`）。 |
| `tls.*` | 关闭 | 共享 TLS 块（`enabled` / `ca-file` / `cert-file` / `key-file` / `insecure-skip-verify` / `server-name`）。 |

探活与健康开关（`ping` / `ping-timeout` / `health`）不在 `Settings` 里：它们是能力策略，
由各能力 starter 在自己的 `Config` 里声明，与 lease TTL、key 前缀同层；绑定后的键名不变
（`spring.<能力>.<实例>.ping` 等）。

`endpoints` 缺失或为空时在**绑定期**报错（`expr:"len($) > 0"`，fail-loud，不会静默连 localhost）。

## 边界：不承载治理与可观测

本适配层只回答"连哪个 etcd、怎么连"，不承载治理（重试 / 限流 / 熔断 / 放火）与可观测
插桩：

- 这些调用打向配置中心 / 注册中心本身，不是对业务服务的数据面调用，没有治理链所需的
  Service 身份；
- 语义只在能力层可见（注册、注销、解析、启动探活），因此可观测由能力层按语义事件埋点，
  不在这一层产出通用 RPC 指标；
- 连接行为（`dial-timeout`、`tls.*` 等）是**启动期静态配置**，运行期不变；运行期变化的
  只有被同步的内容（配置值、规则文档、实例列表）。

方法集本来就以 ctx 为参数，正是为将来可能出现的拦截器留缝；在那之前，这一层保持无状态、
不埋点、不做策略。

## 在能力 starter 中的用法

```go
import (
	"context"

	"go-spring.org/starter-etcd"
)

type etcdConfig struct {
	StarterEtcd.Settings                    // 连接键平铺，见上表
	TTL time.Duration `value:"${ttl:=30s}"` // 能力策略留在本地
	Ping        bool          `value:"${ping:=false}"`
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`
	Health      bool          `value:"${health:=true}"`
}

cli, err := StarterEtcd.New(c.Settings)
if err != nil {
	return err
}
defer cli.Close() // 客户端由能力 starter 持有并关闭

if c.Ping {
	ctx, cancel := context.WithTimeout(context.Background(), c.PingTimeout)
	defer cancel()
	if err := cli.Probe(ctx); err != nil {
		return err
	}
}
```

## 给维护者：新增一个 etcd 能力 starter

1. 能力配置匿名嵌入 `Settings`；lease TTL、key 前缀以及 `ping` / `ping-timeout` /
   `health` 探活开关等能力策略都留在能力自己的结构体里。
2. 在构造函数里调用 `New`；客户端由能力 starter 持有，并在 bean 的 Destroy 里关闭。
3. `ping` 开启时用 `Probe(ctx)` 做启动探测——它对首个 endpoint 发一次 `Status`，顺带验证
   凭据与 TLS 材料，直连、不走治理。`Probe` 不自带超时：预算由调用方经 ctx 下发，取自能力
   自己的 `ping-timeout` 键——所有带 `ping` 的 starter 都遵循这一惯例。
4. 需要新的**连接级**旋钮（地址、超时、TLS 等）时，加到 `Settings` + `ClientParam`，
   所有 etcd 能力自动受益；不要在这里加能力语义。
5. 注册 / 解析等**语义**可观测在能力层埋点，本层不埋点、不加拦截器。

## 可运行示例

各能力 starter 自带 example（真实 etcd 的冒烟）：

- [starter-config-etcd/examples/basic/conf/app.properties](../starter-config-etcd/examples/basic/conf/app.properties)
- [starter-discovery-etcd/examples/basic/docker-compose.yml](../starter-discovery-etcd/examples/basic/docker-compose.yml)
- [starter-governance-etcd/examples/basic/main.go](../starter-governance-etcd/examples/basic/main.go)
- [starter-lock-etcd/examples/basic/observability.go](../starter-lock-etcd/examples/basic/observability.go)
