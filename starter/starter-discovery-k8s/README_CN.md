# starter-discovery-k8s

[English](README.md) | [中文](README_CN.md)

> **支持级别：Tier 2** —— 使用 fake clientset 单测；无集群时示例显式 skip。见[控制面支持矩阵](../SUPPORT_CN.md)。


`starter-discovery-k8s` 为 Go-Spring 提供 **Kubernetes 原生的客户端服务发现**。在
集群内，平台已经把每个 Pod 注册在 Service 之后，因此应用应当直接借助这套平台能力发
现对端，而不必再额外架一套外部注册中心（Nacos/Consul）造成能力重复。

匿名导入本 starter 并声明一个 `backend=k8s` 的 `spring.discovery.<name>` 条目，即可得到
一个名为 `<name>` 的 `discovery.Discovery` 后端 bean（来自 `cloud/discovery`）——裸实例名
即 bean 名，与家族其他注册中心后端的条目到 bean 规则一致。任何支持服务发现的 client
starter——Redis、GORM 等——只需把自己的 `discovery` 字段指向它，就能把 Kubernetes
**Service 名**解析成一组存活的 Pod 端点。本 starter
**只做客户端发现**，不提供写侧注册（Pod 的注册由平台负责）。

## 两种模式

| 模式 | 机制 | 依赖 | RBAC | 取舍 |
| --- | --- | --- | --- | --- |
| `dns`（默认） | 通过 `net.Resolver` 解析 headless Service 的 DNS SRV/A 记录 | 无 | 无 | 零权限、简单；但变更感知受 DNS TTL + `refresh-interval` 限制，且无逐端点元数据。 |
| `endpointslice` | client-go informer 监听 `discovery.k8s.io/v1` EndpointSlice | client-go | `get/list/watch endpointslices` | 实时（扩缩容即刻触发），携带 Pod 元数据（zone、ready 状态）；需要 Kubernetes 客户端与 RBAC。 |

## 安装

```bash
go get go-spring.org/starter-discovery-k8s
```

## 快速开始

### 1. 导入包

```go
import _ "go-spring.org/starter-discovery-k8s"
```

### 2. 声明一个后端

DNS 模式，面向 headless Service，用命名端口做 SRV 查询：

```properties
spring.discovery.main.backend=k8s
spring.discovery.main.mode=dns
spring.discovery.main.namespace=default
spring.discovery.main.port-name=grpc
spring.discovery.main.cluster-domain=cluster.local
spring.discovery.main.refresh-interval=5s
```

EndpointSlice 模式（实时；需要 RBAC——见 [examples/basic/wiring_test.go/deploy/rbac.yaml](examples/basic/wiring_test.go/deploy/rbac.yaml)）：

```properties
spring.discovery.main.backend=k8s
spring.discovery.main.mode=endpointslice
spring.discovery.main.namespace=default
spring.discovery.main.port-name=grpc
# kubeconfig 留空则用集群内 ServiceAccount 鉴权；集群外运行时填写路径。
```

### 3. 在 client 中消费

上面的条目声明的 bean 是 `main`，这就是 client 要引用的名字。例如 Redis 客户端
通过它解析地址：

```properties
spring.redis.cache.backend=redigo
spring.redis.cache.service-name=my-redis   # Kubernetes Service 名
spring.redis.cache.discovery=main             # 本后端
```

此时 Redis 客户端会拨向 `my-redis` Service 的存活 Pod，并随 Pod 上下线刷新。直接通过
注入后端 bean 解析 Service 的用法见 [examples/basic/wiring_test.go/main.go](examples/basic/wiring_test.go/main.go)。

**不要**为了让它注册本实例而设置 `spring.registration.service-name` / `.addr`：本后端不
提供写侧注册，且在没有任何写侧后端时会由 discovery 核心启动失败，而不是静默
地什么都不发布。

## 配置项

绑定在 `spring.discovery.<name>` 下；`backend` 选中本 starter：

| 键 | 默认值 | 适用模式 | 说明 |
| --- | --- | --- | --- |
| `backend` | （必填） | 两者 | 必须为 `k8s`。 |
| `mode` | `dns` | 两者 | `dns` 或 `endpointslice`。 |
| `namespace` | `default` | 两者 | 目标 Service 所在命名空间。 |
| `port-name` | （空） | 两者 | 选择的命名端口。`dns` 模式下非空触发 SRV 查询，空则退回用 `port` 的 A 查询。 |
| `port` | `0` | 两者 | `port-name` 为空时使用的数字端口（`dns` A 记录模式必填）。 |
| `cluster-domain` | `cluster.local` | dns | 构造 Service FQDN 用的集群 DNS 后缀。 |
| `refresh-interval` | `10s` | dns | DNS watcher 重新解析以感知变更的间隔。 |
| `kubeconfig` | （空） | endpointslice | kubeconfig 路径；空则用集群内 ServiceAccount 鉴权。 |
| `resync-period` | `0` | endpointslice | informer 重新同步周期；`0` 表示纯事件驱动。 |

## 工作原理

- 条目到 bean 的映射在容器的 Bean 注册阶段声明，早于任何 client 构造函数运行——因此
  Redis/GORM 客户端在配置里写 `<name>` 时，容器已经知道这个 bean。后端本身在注入
  时才构建，所以没人引用的条目不花任何代价。
- **DNS 模式** 解析 `<service>.<namespace>.svc.<cluster-domain>`。设置了
  `port-name` 时发起 SRV 查询（`_<port-name>._tcp.<fqdn>`）拿到地址+端口；否则用 A
  查询并配上 `port`。watcher 按 `refresh-interval` 轮询，仅在端点集合变化时才推送快照。
- **EndpointSlice 模式** 运行一个 client-go 共享 informer，范围限定为该 Service 的
  EndpointSlice（标签 `kubernetes.io/service-name=<service>`）。每次 add/update/delete
  都从 informer 缓存重算快照。端点的 `Healthy` 来自 slice 的 `Ready` 条件，并带
  `zone` 元数据。
- 关闭时由后端 bean 的析构函数关闭后端；只有 informer 后端持有需要释放的资源。

### 日志 tag

本模块的运行期日志使用 tag `_app_discovery_k8s`（k8s 注册中心）。如需与主日志分开单独调整，可为该 tag 绑定独立的 logger：

```properties
logger.discovery_k8s.type=Logger
logger.discovery_k8s.level=WARN
logger.discovery_k8s.tag=_app_discovery_k8s
```

## 在集群内验证

单元测试用 fake resolver 与 client-go fake clientset 覆盖了两种模式。完整的端到端验证
需要真实集群：

```bash
kubectl apply -f examples/basic/wiring_test.go/deploy/demo-service.yaml   # 目标 Deployment + headless Service
kubectl apply -f examples/basic/wiring_test.go/deploy/rbac.yaml           # 仅 endpointslice 模式需要
# 为 examples/basic/wiring_test.go/ 构建并推送镜像，apply examples/basic/wiring_test.go/deploy/consumer.yaml，然后：
kubectl logs deploy/discovery-k8s-example            # 打印解析出的 Pod 端点
kubectl scale deploy/demo --replicas=4              # 候选池实时更新
```

## 设计说明

* **一个名字一个 bean。** `spring.discovery` 下的一个名字就是一个条目，不论
  `backend` 是什么，因此只会产出一个 bean `<name>`；bean 名重复仍由容器拒绝，
  而不是静默互相覆盖。
* **DNS 模式需要端口信息才能解析。** SRV 模式需 `port-name`；A 记录模式需 `port`。
  两者都不设会在校验期被拒绝——不存在默认端口。
* **本后端是只读的。** 它从不发布本进程，因此家族级注册键
  （`spring.registration.service-name` / `.addr`）在这里不生效；只配了 k8s 条目却设置
  它们，会在 discovery 核心处以“no discovery center is configured”启动失败——这是
  刻意为之的响亮信号，而非静默空转。
* **条目映射是提前的，后端是惰性的。** `<name>` 名字在容器的 Bean 注册阶段登记
  （因此客户端可以在配置里引用它），但后端只在被注入时才构建——没人引用的条目零代价。
