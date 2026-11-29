# starter-etcd

[English](README.md) | [中文](README_CN.md)

`starter-etcd` 是 etcd 能力的**共享适配层**，服务于
`starter-config-etcd`、`starter-discovery-etcd`、`starter-governance-etcd`、
`starter-lock-etcd`。它是 *component* starter，不是叶子 starter：

- **没有 `init()`、不注册任何 bean** —— 被 import 时不产生任何副作用；
- 只拥有 etcd 连接配置块（[`Settings`](config.go)）的唯一定义，以及由它构造
  `clientv3.Client` 的唯一实现（[`New`](client.go) 返回我们自己的
  [`Client`](client.go) 封装：方法集覆盖实际用到的 SDK 面，外加
  [`Client.Probe`](client.go)）；
- 各能力 starter 匿名嵌入 `Settings`（键保持扁平：`endpoints`、`username`、
  `password`、`dial-timeout`、`tls.*`），在自己的构造函数里调 `New`，
  客户端的持有与关闭仍归各自 starter。

## 在能力 starter 中的用法

```go
import etcdstarter "go-spring.org/starter-etcd"

type Config struct {
	etcdstarter.Settings                      // endpoints / username / password / dial-timeout / tls.*
	TTL time.Duration `value:"${ttl:=30s}"`   // 能力特有的策略仍留在本地
}

cli, err := etcdstarter.New(c.Settings)   // *Client: 对 SDK 的封装
if err != nil { return err }
defer cli.Close()                        // 客户端由调用方持有

if c.Ping {
	if err := cli.Probe(ctx, c.Endpoints[0], c.DialTimeout); err != nil {
		return err
	}
}
```

业务应用不需要直接依赖本模块，依赖所需的能力 starter 即可。
