# starter-config-k8s

[English](README.md) | [中文](README_CN.md)

> **支持级别：Tier 2** —— 使用 fake clientset 单测；无集群时示例显式 skip。见[控制面支持矩阵](../SUPPORT_CN.md)。


`starter-config-k8s` **直接通过 API Server 读取 Kubernetes ConfigMap 或 Secret**，作为
可热更新的配置源。它与 [starter-config-file](../starter-config-file) 互补：file starter 监听
挂载卷，受 kubelet 投影延迟影响（Secret 轮转约 1 分钟）；本 starter 用 client-go informer 直接
watch 对象，`kubectl edit configmap` 数秒内即可传播到绑定的 `gs.Dync` 字段，且可跨
ServiceAccount 有权读取的任意命名空间。

空导入本 starter 会注册一个 `k8s` 配置 Provider，通过 `spring.config.import` 消费。这是一个
**纯 provider** starter：没有可注入的配置 bean，连接参数从 source 串解析。

| Starter | 机制 | 依赖 | RBAC | 适用 |
| --- | --- | --- | --- | --- |
| `starter-config-file` | 监听挂载卷（`..data` 软链切换） | 无 | 无 | 零权限；可容忍 kubelet 投影延迟。 |
| `starter-config-k8s` | 对 ConfigMap/Secret 的 client-go informer | client-go | `get/list/watch` | 即时传播；可跨命名空间。 |

## 安装

```bash
go get go-spring.org/starter-config-k8s
```

## 快速开始

### 1. 引入包

```go
import _ "go-spring.org/starter-config-k8s"
```

### 2. 从 ConfigMap/Secret 导入配置

在配置文件中使用 Provider 语法声明导入
`[optional:]k8s:<kind>/<name>?<query>`：

```properties
spring.config.import=k8s:configmap/app-config?namespace=default&key=application.yaml
```

查询参数：

| 部分 | 默认 | 说明 |
| --- | --- | --- |
| `<kind>` | — | `configmap` 或 `secret`（必填）。 |
| `<name>` | — | 对象名（必填）。 |
| `namespace` | `default` | 对象命名空间。 |
| `key` | （全部） | 设置后只读取该条 `data`。 |
| `format` | （按扩展名） | 为无可识别扩展名的条目强制指定解析器（`yaml`/`properties`/`toml`/`json`）。 |
| `kubeconfig` | （空） | kubeconfig 路径；留空使用集群内认证。 |

- `secret/<name>` 改为读取 Secret（其 `data` 已完成 base64 解码）。
- 加 `optional:`（`optional:k8s:configmap/...`）可在 ConfigMap/Secret 对象不存在时仍正常启动
  ——跳过读取，绑定字段回退到默认值；API server 不可达、RBAC 不足等拉取失败仍启动失败。
- 集群外运行时追加 `&kubeconfig=/home/me/.kube/config`。

每条 `data` 按其 key 的扩展名解析为配置文档（`application.yaml` → YAML）并展平为属性，与
file starter 的目录语义一致；无可识别扩展名且未强制 `format` 的条目会被跳过（除非通过 `key`
显式选中）。

### 3. 绑定动态字段

```go
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}
```

`kubectl edit configmap app-config`（修改 `demo.message`）数秒内即更新绑定字段，无需重启。

## RBAC

ServiceAccount 需在其命名空间内对目标 `configmaps`/`secrets` 拥有 `get/list/watch`
（`get` 用于首次读取，`list/watch` 用于 informer）。见
[examples/basic/deploy/rbac.yaml](examples/basic/deploy/rbac.yaml)。

## 集群内验证

单元测试用 client-go fake clientset 覆盖了解析/读取/key 过滤/optional 缺失以及 informer 驱动的
refresh。端到端热更新需要真实集群：

```bash
kubectl apply -f examples/basic/deploy/rbac.yaml
kubectl apply -f examples/basic/deploy/configmap.yaml
# 为 examples/basic/ 构建并推送镜像，再 apply examples/basic/deploy/deployment.yaml，然后：
kubectl logs deploy/config-k8s-example      # 打印来自 ConfigMap 的 demo.message
kubectl edit configmap app-config           # 修改 demo.message；字段热更新
```

## 工作原理

- provider 启动时读取一次对象，将其 `data` 展平为属性，并安装一个限定命名空间与名称的
  informer。
- 对象的每次 add/update/delete（inform 初次 LIST 快照除外）触发一次全局属性 refresh，重跑 provider 并把新值传播到绑定的
  `gs.Dync` 字段。refresh 经进程级门面 `gs.RefreshProperties(ctx)` 触达框架——不再有
  autowire 注入的 refresher。
- controller 的 `Close` —— 运行时在关停时调用的 provider 生命周期钩子 —— 停止所有
  informer 并丢弃缓存的 clientset；下一次 `Load` 会重新构建 informer 与 client。

## 设计要点

**收窄的 client 缝隙让测试无需真集群。** provider 依赖的是只暴露所需 `CoreV1`
读能力的 `k8sClient` 接口，而不是直接接 `*kubernetes.Clientset`。测试注入
client-go 的 fake clientset，解析/读取/过滤/热刷新覆盖全部离线运行；只有在
生产路径上，`buildClient` 才从 in-cluster 配置或 kubeconfig 构建真 client。

**否决自造 watcher，选用 `SharedInformerFactory`。** informer 已提供 resync、
连接重试与事件合并；在裸 watch 上手写这些是无谓的重复，还会引入更多失败模式。

### 日志 tag

本模块的运行期日志使用 tag `_app_config_k8s`（k8s 配置源）。如需与主日志分开单独调整，可为该 tag 绑定独立的 logger：

```properties
logger.config_k8s.type=Logger
logger.config_k8s.level=WARN
logger.config_k8s.tag=_app_config_k8s
```

完整参考（逐 key 语义、装配时序、故障演练）见 [USAGE_CN.md](USAGE_CN.md)。
