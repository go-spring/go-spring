# starter-k8s

[English](README.md) | [中文](README_CN.md)

`starter-k8s` 是 Kubernetes 能力的**共享适配层**，服务于
`starter-config-k8s`、`starter-discovery-k8s`、`starter-lock-k8s`。
它是 *component* starter，不是叶子 starter：

- **没有 `init()`、不注册任何 bean** —— 被 import 时不产生任何副作用；
- 只拥有“取 REST config（有 kubeconfig 用文件，否则走 in-cluster）并构造
  clientset”的唯一实现：[`Settings`](config.go)、[`RESTConfig`](client.go)、
  [`NewClientset`](client.go)；
- 各能力 starter 匿名嵌入 `Settings`（`kubeconfig` 键保持扁平），在自己的构造函数里
  调 `NewClientset`，客户端仍由各自持有。

namespace、对象类型、lease 命名与 RBAC 预期留在各自能力 starter。

## 在能力 starter 中的用法

```go
import k8sstarter "go-spring.org/starter-k8s"

type Config struct {
	k8sstarter.Settings                              // kubeconfig（空 = in-cluster）
	Namespace string `value:"${namespace:=default}"` // 能力特有的策略仍留在本地
}

cli, err := k8sstarter.NewClientset(c.Settings)
if err != nil { return err }                        // 坏配置在启动期失败
```

业务应用不需要直接依赖本模块，依赖所需的能力 starter 即可。
