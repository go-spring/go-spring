# starter-consul

[English](README.md) | [中文](README_CN.md)

`starter-consul` 是 Consul 能力的**共享适配层**，服务于
`starter-config-consul`、`starter-discovery-consul`、`starter-lock-consul`。
它是 *component* starter，不是叶子 starter：

- **没有 `init()`、不注册任何 bean** —— 被 import 时不产生任何副作用；
- 只拥有 Consul agent 连接配置块（[`Settings`](config.go)）的唯一定义，以及由它构造
  `api.Client` 的唯一实现（[`Config`](client.go)、[`New`](client.go)）；`New` 返回我们自己的
  [`Client`](client.go) 类型——承载实际用到的 SDK 面与启动探活，ctx 显式，便于以后套拦截。
  调用方持有具体的 `*Client`；测试用 gs-mock 的结构体方法 mock 或真实假 agent。
- 各能力 starter 匿名嵌入 `Settings`（键保持扁平：`address`、`scheme`、`token`、
  `datacenter`、`namespace`、`tls.*`），在自己的构造函数里调 `New`，客户端仍由各自持有。

scheme 规则也统一在共享层：`tls.enabled=true` 在未显式指定非 http scheme 时隐含
`https`，避免“开了 TLS 却仍走明文”的静默错误。

## 在能力 starter 中的用法

```go
import consulstarter "go-spring.org/starter-consul"

type Config struct {
	consulstarter.Settings                        // address / scheme / token / datacenter / namespace / tls.*
	TTL time.Duration `value:"${ttl:=30s}"`       // 能力特有的策略仍留在本地
}

cli, err := consulstarter.New(c.Settings)
if err != nil { return err }

if c.Ping {
	if err := cli.Probe(ctx); err != nil {
		return err
	}
}
```

业务应用不需要直接依赖本模块，依赖所需的能力 starter 即可。
