# starter-nacos

[English](README.md) | [中文](README_CN.md)

`starter-nacos` 是 Nacos 能力的**共享适配层**，服务于
`starter-config-nacos`、`starter-discovery-nacos`、`starter-governance-nacos`。
它是 *component* starter，不是叶子 starter：

- **没有 `init()`、不注册任何 bean** —— 被 import 时不产生任何副作用；
- 只拥有 Nacos 服务端连接配置块（[`Settings`](config.go)）的唯一定义，以及由它构造
  SDK config / naming 客户端的唯一实现（[`ClientParam`](client.go)，以及
  [`NewConfigClient`](client.go) / [`NewNamingClient`](client.go) 返回我们自己的
  [`ConfigClient`](client.go) / [`NamingClient`](client.go) 封装：方法集覆盖实际用到的
  SDK 面与启动探活）；
- 各能力 starter 匿名嵌入 `Settings`（键保持扁平：`server`、`namespace`、
  `username`、`password`、`timeout-ms`、`tls.*`），在自己的构造函数里调构造器，
  客户端仍由各自持有并关闭。

## 在能力 starter 中的用法

```go
import nacosstarter "go-spring.org/starter-nacos"

type Config struct {
	nacosstarter.Settings                          // server / namespace / username / password / timeout-ms / tls.*
	Group string `value:"${group:=DEFAULT_GROUP}"` // 能力特有的策略仍留在本地
}

cli, err := nacosstarter.NewNamingClient(c.Settings)
if err != nil { return err }
defer cli.Close()                                  // 客户端由调用方持有

if c.Ping {
	if err := cli.Probe(ctx, c.Namespace, c.Group); err != nil {
		return err
	}
}
```

超时键早于共享块的能力（governance 的 `dial-timeout`）保留自己的键，构造前拷入
`Settings.TimeoutMs`。

业务应用不需要直接依赖本模块，依赖所需的能力 starter 即可。
