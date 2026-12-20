# starter-k8s

[English](README.md) | [中文](README_CN.md)

`starter-k8s` 是 Kubernetes 能力的**共享适配层**，只服务于 k8s 能力 starter —
`starter-config-k8s`、`starter-discovery-k8s`、`starter-lock-k8s`。
**业务应用不直接依赖它**，依赖所需的能力 starter 即可。

它是 *component* starter，不是叶子 starter：

- **不声明 `init()`、不注册任何 bean** —— 被 import 时无运行期副作用
  （只在包初始化时声明一个 log tag，不产生任何输出）；
- 它拥有“连接块”（[`Settings`](config.go)）与“如何构造 clientset”
  （[`NewClientset`](client.go)）的唯一实现；选 config 这一步是内部的
  （`restConfig`），避免有人绕开唯一路径；
- 它同时拥有每个消费方都需要的接缝：
  [`UseGoSpringLogging`](client.go)，把 client-go/klog 接进 gs 日志轨道的
  `_rpc_k8s`，而不是写 stderr；
- 各能力 starter 匿名嵌入 `Settings`（`kubeconfig` 扁平绑定），在自己的构造函数里
  调 `NewClientset`，客户端仍由各自持有并释放。

## 连接配置

| Key | 默认值 | 说明 |
|---|---|---|
| `kubeconfig` | （空 = in-cluster） | 集群外运行（本地开发、测试）时的 kubeconfig 文件路径。为空则使用 in-cluster 的 ServiceAccount 配置；在集群外走这条路径会在构造期失败。 |

除此之外没有可配项。凭据、TLS、代理都来自 kubeconfig 文件或 ServiceAccount；
**刻意不提供限流键**：client-go 的 5 QPS / 10 burst 对本层控制面调用量足够
（Lease 每 TTL/3 续约、每个 informer 一次 list 加一个长 watch），
公开调参键只会成为没有真实需求的契约。

`starter-config-k8s` 是唯一不绑定配置块的消费方——它从 source URL 取
`kubeconfig`，直接构造 `Settings`。

## 边界：不提供 probe helper，不做治理

本适配层只回答“连哪个集群、怎么建客户端”。

- **不提供 probe helper。** `NewClientset` 只读文件、建 transport，**不拨号**。
  第一次真实 API 调用就是可达性检查，而且与 health 端点不同，它还能覆盖 RBAC 错误。
  再加一个 probe 只会重复这次调用，并凭空多一个启动开关。
- **不做治理。** 这些调用打向 Kubernetes API 本身，不是业务服务，没有 Service
  身份可供治理链（重试 / 限流 / 熔断 / 放火）挂载。
- **不做可观测。** 语义只在能力层可见（配置 watch、服务解析、租约获取），
  可观测由能力层以语义事件上报，而不是在本层发通用 RPC 指标。

namespace、对象类型、lease 命名与 RBAC 预期留在各自能力 starter。

## 在能力 starter 中的用法

```go
import k8sstarter "go-spring.org/starter-k8s"

type Config struct {
	k8sstarter.Settings                                 // kubeconfig（空 = in-cluster）
	Namespace    string `value:"${namespace:=default}"` // 能力特有的策略仍留在本地
}

k8sstarter.UseGoSpringLogging()
cli, err := k8sstarter.NewClientset(c.Settings)
if err != nil { return err }                            // 坏配置在启动期失败
```

## 维护者：如何新增一个 k8s 能力 starter

1. 在能力配置里匿名嵌入 `Settings`；namespace、对象类型、lease 命名、RBAC 预期
   留在能力自己的结构体。
2. 在构造函数里调用 `UseGoSpringLogging` 与 `NewClientset`；客户端及其生命周期
   由能力 starter 持有。
3. 不要加启动 probe：第一次真实 API 调用就是可达性与 RBAC 检查。能力确实需要时，
   那是它自己的调用、自己的超时——本层不新增。
4. 新增**连接级**开关（kubeconfig 从哪来，……）放 `Settings` + `restConfig`，
   让所有 k8s 能力继承；绝不放能力语义。
5. **语义**可观测由能力层上报；本层不发任何指标，也不生长 interceptor。

## 可运行示例

每个能力 starter 都带一个针对真实集群的示例（`KUBECONFIG` 指定 kubeconfig，
或在集群内运行）：

- [starter-config-k8s/examples/basic/conf/app.properties](../starter-config-k8s/examples/basic/conf/app.properties)
- [starter-discovery-k8s/examples/basic/go.mod](../starter-discovery-k8s/examples/basic/go.mod)
- [starter-lock-k8s/examples/basic/conf/app.properties](../starter-lock-k8s/examples/basic/conf/app.properties)
