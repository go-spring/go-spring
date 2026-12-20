# starter-discovery-nacos

[English](README.md) | [中文](README_CN.md)

> **支持级别：Tier 1** —— 已在 Nacos 2.4.3 / 3.2.2 及 Polaris（Nacos 协议兼容）上由真实后端冒烟验证，并覆盖 namespace 隔离。见[控制面支持矩阵](../SUPPORT_CN.md)。


`starter-discovery-nacos` 把 Nacos 适配为服务注册中心：每一个配置的 Nacos 服务端都成为
一个后端 bean，同时服务命名习语的两半 —— 写侧（把**当前实例**注册进 Nacos）与读侧
（供解析其他实例的 `cloud/discovery` 后端）。它相当于 Spring Cloud Alibaba
`nacos-discovery` 的 Go-Spring 对应物，也是 [starter-config-nacos](../starter-config-nacos)
配置角色的注册角色对应物（两者是配置前缀各自独立的两个 starter）。

适用于**虚机 / 裸机 / 混合**部署，即平台不替你注册实例的场景。**纯 Kubernetes**
下则完全用不到本 starter：平台已把每个 Pod 注册在 Service 之后，你用
[starter-discovery-k8s](../starter-discovery-k8s)（家族中只做发现的后端）去**发现**对端即可，无需注册。

本 starter 注册的是一个**朴素实例**（任意传输协议 —— HTTP、gRPC……）。RPC 框架的
provider 注册仍保持框架原生，不在本 starter 范围内（见
[starter/DESIGN_CN.md §3](../DESIGN_CN.md)）。

## 命名条目，一个中心一个 bean

配置是一张**带命名条目的能力表**：每个 Nacos 服务端一个 `spring.discovery.<name>.*`
条目，每个条目都带 `backend=nacos`（与 `spring.lock` / `spring.gorm` 同形）。没有默认
条目、没有匿名条目 —— 名字就是地址的一部分。每个条目成为**一个**名为 `<name>` 的后端
bean，同时实现 `registration.Registry`（写）与 `discovery.Discovery`（读），共享该条目的
client 与 namespace/group/cluster：

```properties
spring.discovery.main.backend=nacos
spring.discovery.main.server=10.0.0.1:8848
spring.discovery.dr.backend=nacos
spring.discovery.dr.server=10.0.2.1:8848   # 第二个中心，bean 名 dr
```

两个条目 = 一次注册同时写入两个 Nacos（Dubbo 式默认双写）；不同后端（nacos +
zookeeper……）的条目也可以在同一应用里自由混用，且 bean 名跨后端永不冲突 —— 一个名字
就是一个条目。

## 注册归 starter-discovery 所有

导入本 starter 会传递导入注册核心 [cloud/discovery](../../cloud/discovery)：唯一的
`discoveryServer`（`gs.Server`）收集**所有**后端的全部 registry bean，在应用就绪后把实例
注册进**每一个**已配置的中心，停机开始时（经 `PreStop`）从所有中心注销，并广播
`UpdateWeight`。任一中心注册失败即启动失败，各中心的消费侧视图因此不会分裂。

注册意图由 `spring.registration.service-name`（连同 `spring.registration.addr`）表达，所有中心
共享。纯消费方应用只配置连接条目，不注册任何实例。

## 安装

```bash
go get go-spring.org/starter-discovery-nacos
```

## 快速上手

### 1. 匿名导入

```go
import _ "go-spring.org/starter-discovery-nacos"
```

### 2. 配置 Nacos 服务与实例

```properties
# 一个 Nacos 服务端 = 一个命名条目（backend 选 nacos；server 必填）。
spring.discovery.main.backend=nacos
spring.discovery.main.server=127.0.0.1:8848
spring.discovery.main.group=DEFAULT_GROUP
spring.discovery.main.cluster=DEFAULT

# 要注册的实例（与后端无关，所有中心共享）。
spring.registration.service-name=orders
spring.registration.addr=10.0.0.5:8080
spring.registration.weight=100
spring.registration.metadata.zone=cn-north
spring.registration.metadata.version=v1
```

到此即可：启动时把实例注册为每个已配置条目中的**临时（ephemeral）实例**，由 SDK 自身的
心跳保活；停机时处处注销。

## 发现

消费方引用条目的 **bean 名** —— 不存在任何 discovery 专属 key。该 bean 读侧惰性：从不引用
它的应用不为发现半区付出任何成本。

```properties
spring.discovery.main.backend=nacos
spring.discovery.main.server=127.0.0.1:8848
spring.http-client.instances.users.discovery=main
```

读写共享该条目的 namespace/group/cluster，天然不会漂移。

## 配置项

连接配置，按条目绑定于 `spring.discovery.<name>`：

| 键 | 默认值 | 说明 |
| --- | --- | --- |
| `backend` | （必填） | 所用实现，本 starter 必须为 `nacos`。条目缺 `backend` 时启动报 "backend is required"；写了别的后端的条目不会按本表校验。 |
| `server` | （必填） | Nacos 地址：单个 `host:port`，或逗号分隔的集群列表；缺失时绑定期报错。 |
| `namespace` | （空） | 注册到的 namespace id，空则用 `public`。 |
| `group` | `DEFAULT_GROUP` | 服务分组；客户端须在同一分组下解析。 |
| `cluster` | `DEFAULT` | 实例所属的 Nacos 集群名。 |
| `username` | （空） | 认证用户名，匿名集群留空。 |
| `password` | （空） | 认证密码。 |
| `timeout` | `5s` | 单次调用超时，含启动探测（`ping=true` 时）。SDK 说毫秒，键保持 duration，与全框架其他超时一致。 |
| `tls.enabled` | `false` | 打开共享 TLS 配置块（TLS 版 Nacos 服务端）。 |
| `tls.ca-file` | (空) | 服务端 CA 证书（自建 CA）。 |
| `tls.cert-file` / `tls.key-file` | (空) | mTLS 客户端证书/私钥。 |
| `tls.insecure-skip-verify` | `false` | 跳过服务端证书校验（仅测试用）。 |
| `scheme` | （空，SDK 默认 `http`） | 服务端协议；走 HTTPS 或统一 scheme 时设置。 |
| `context-path` | （空，SDK 默认 `/nacos`） | 服务端上下文路径；反代/网关改写路径时设置。 |
| `grpc-port` | `0`（SDK 默认服务端端口 + 1000） | 服务端 gRPC 端口；端口映射不一致时设置。 |
| `log-dir` | （空，SDK 默认工作目录下 `./log`） | SDK 自身日志目录。 |
| `cache-dir` | （空，SDK 默认工作目录下 `./cache`） | SDK 快照缓存目录。 |
| `log-level` | （空，即 `info`） | `debug` / `info` / `warn` / `error`。 |
| `enabled` | `true` | 不删配置即可关闭该条目；关闭的条目不贡献任何 bean。 |
| `ping` | `false` | 构造时探测一次服务端，不可达则启动失败（默认关闭：中心未就绪不应阻塞应用启动）。 |
| `health` | `true` | 为该条目贡献名为 `discovery-nacos:<name>` 的 `health.Indicator` bean（actuator 就绪/启动探针）。 |

实例配置，绑定在独立的 `spring.registration` 表下（描述实例本身，与注册中心后端无关）：

| 键 | 默认值 | 说明 |
| --- | --- | --- |
| `service-name` | （空） | 要发布的逻辑名；设置它即表达注册意图（同时激活 `discoveryServer` bean）。 |
| `addr` | （注册时必填） | 对外通告的可连 `host:port`。Nacos 按 ip:port 识别实例，因此没有 id key。 |
| `weight` | `100` | 负载均衡权重；写入时负值归一为 `1`，`0` 即摘流。 |
| `metadata.*` | （无） | 随实例存储的任意键值属性。 |

## 工作原理

- 每个条目的后端 bean 立即构造：构建 naming client，`ping=true` 时探测服务端（列举服务），
  配置错误或不可达的 Nacos 会让启动失败，每条目一次。
- cloud/governance/controlplane/registration 核心的 `discoveryServer` 收集每个后端的 registry，等待就绪，然后把实例
  作为**临时实例**注册进每个中心。Nacos SDK 以后台心跳保活；若进程未注销就退出，Nacos
  会自动摘除。
- 停机时 `PreStop` 在 pre-stop 延迟之前向每个中心注销，让发现体系在在途请求仍被服务时就
  摘掉它。`Stop` 作为幂等兜底再次注销。

## 治理与可观测边界

注册、发现与 `ping` 探活都是发往注册中心本身的控制面调用，不是对业务服务的数据面调用，
因此**不走治理链**（重试 / 限流 / 熔断 / 放火）——探活同样直连、豁免治理，与框架"探针
豁免靠构造"的规则一致。

可观测在**本层**做，不在共享适配层 `starter-nacos`：读侧的 `discovery.Observer` 观察每次
解析同步，写侧的 `registration.Observer` 观察注册 / 改权重 / 注销，span 与指标携带
`discovery.system`、`discovery.service` 等标签。共享适配层只提供 ctx 显式的方法集，作为
未来拦截器的缝，自身不埋点。

连接参数（`timeout` 等）是**启动期静态配置**，运行期修改需重启。运行期可变的只有
`UpdateWeight` 的权重，以及直接改注册中心里的实例本身。

## 冒烟测试

[examples/basic/wiring_test.go/check.sh](examples/basic/wiring_test.go/check.sh) 先跑单测，再（在有 Docker 时）启动一个 Nacos
standalone 服务，启动 [examples/basic/wiring_test.go](examples/basic/wiring_test.go/main.go)（注册、回读命名服务、然后向自己发
SIGTERM 以触发注销路径），并断言实例已出现。无 Docker 时优雅跳过。

### 运行时权重调整

`Server.UpdateWeight(ctx, weight)`（`discoveryServer` bean 上）不注销实例、仅以新权重在
**每一个**中心重新宣告：消费端（loadbalance 池）在下一个发现快照生效。权重 0 即摘流
（不接流量但保持注册），是下线前零损失轮转的标准一步。运维也可以直接改某个注册中心
里的权重值，效果等同。

### 日志 tag

本模块的运行期日志使用 tag `_app_discovery_nacos`（nacos 注册中心）。如需与主日志分开单独调整，可为该 tag 绑定独立的 logger：

```properties
logger.discovery_nacos.type=Logger
logger.discovery_nacos.level=WARN
logger.discovery_nacos.tag=_app_discovery_nacos
```
