# starter-dubbo

[English](README.md) | [中文](README_CN.md)

`starter-dubbo` 遵循 dubbo-go 自己的模型：**一个进程级 `dubbo.Instance` + 每个配置条目一个 server**。
它只有**一条配置路径**，不是一组并列的扩展点：

- 原生能力 → dubbo-go 的 `dubbogo.yaml`
- 端点 → `spring.dubbo.server.<name>`
- 服务注册 → 一个 `RegisterFunc` bean

```go
func init() {
	gs.Provide(func(repo *Repo) StarterDubbo.RegisterFunc {
		return func(name string, s *server.Server) error {
			return greet.RegisterGreetServiceHandler(s, &GreetServiceImpl{repo: repo})
		}
	})
}
```

```properties
spring.dubbo.global.config-file=conf/dubbogo.yaml

spring.dubbo.server.api.addr=127.0.0.1:20000
```

```yaml
# conf/dubbogo.yaml
dubbo:
  application:
    name: greeter
  registries:
    zk:
      protocol: zookeeper
      address: 127.0.0.1:2181
```

## 配置

### `spring.dubbo.global` —— 进程级 instance

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.dubbo.global.name` | `go-spring` | dubbo 应用名；dubbo-go 注册与内部服务携带的身份 |
| `spring.dubbo.global.config-file` | — | 原生 `dubbogo.yaml` 路径，见下文 |

### `spring.dubbo.server.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.dubbo.server.<name>.addr` | —（必填） | 监听地址 `host:port`；不配置则该 server 不存在 |
| `spring.dubbo.server.<name>.protocol` | `tri` | dubbo 协议：`tri`、`dubbo`、`jsonrpc` 或 `rest` |
| `spring.dubbo.server.<name>.register-func` | — | 注册该 server 服务的 `RegisterFunc` bean 名。留空表示容器里唯一的 `RegisterFunc` bean——只有一个时没问题；注册多个后留空即歧义报错，须写明用哪个 |

bean 名为 `dubbo.<name>`；`<name>` 同时作为 dubbo-go 的 protocol config ID。

## 原生 `dubbogo.yaml`

文件的 `dubbo:` 块被直接反序列化进 dubbo-go 的 `InstanceOptions`——**不做字段级翻译，也不在 gs 侧镜像**——
因此注册中心、配置中心、元数据上报、指标、otel 追踪、TLS、优雅关闭、日志、路由、
provider/consumer 默认值和协议参数都按 dubbo-go 文档的方式配置。

文件里的协议按种类作用于 server：条目写 `protocol=tri`，就使用文件里 `tri` 的协议配置；
端点（addr）和 protocol id 仍由条目提供。

```yaml
dubbo:
  application:
    name: greeter
  protocols:
    tri:
      name: tri
      triple:
        max-server-recv-msg-size: 4KiB
```

需要知道的规则：

- 构造期读一次；文件缺失或格式错误会在启动前报错。dubbo-go 的 active-profile、
  `${...}` 占位符与热重载属于运行期 loader 能力，这里不生效。
- 文件叠加在 `spring.dubbo.global.name` 之上：文件里的 name 生效。
- 两个 `protocols` 条目声明同一种类时无法同时生效，构造期直接报错，而不是随机挑一个。

## 服务注册

`RegisterFunc func(name string, s *server.Server) error` 是唯一的代码接缝。它决定 server bean 是否存在
（没有它就没有要服务的服务，不会注册任何 `gs.Server`），并拿到原生 `*server.Server`，所以
group/version、集群、负载均衡、重试、序列化、accesslog、tps/execute limit、token、auth、filter
等服务级配置都在注册时传。

条目用哪个 bean 是显式配置，不靠 bean 命名约定：`register-func` 指名，留空表示唯一的
`RegisterFunc` bean。两种用法，一个进程里选一种：

**集中式（一个分发器）。** 只注册一个 `RegisterFunc`，所有条目都不写 `register-func`，函数里按
`name` 分发。模块化留在普通 Go 代码里：每个包导出自己的注册函数，switch 调用它们。

**分散式（每个 server 一个 bean）。** 注册 N 个具名 `RegisterFunc`，每个条目用 `register-func` 指名。

两者不能通过"留空"混用：一旦容器里存在多个 `RegisterFunc`，没写 `register-func` 的条目就是歧义错误。
这是刻意的——选择永远能在配置里看见。

## 能力覆盖

| Dubbo 能力 | 在 Go-Spring 里怎么用 |
| --- | --- |
| application、registries、config-center、metadata-report、metrics、otel tracing、TLS、shutdown、logger、router、provider/consumer 默认值、custom、profiles | 原生 `dubbogo.yaml` |
| 协议调优（triple keep-alive、消息大小、协议参数） | 文件里的 `protocols:`，按条目的协议种类匹配 |
| 端点与 protocol id | `spring.dubbo.server.<name>.addr/protocol` |
| 服务注册与服务级配置（group、version、集群、负载均衡、重试、序列化、accesslog、tps/execute limit、token、auth、filter） | `RegisterFunc` → `s.Register(..., server.With...)` |
| 选择注册 bean | `spring.dubbo.server.<name>.register-func` |
| 消费方 / 客户端 | 注入进程级 `*dubbo.Instance` 调用 `NewClient`；文件的 registries 与 `consumer:` 默认值生效 |
| 一个进程多个 server | 每个 server 一个 `spring.dubbo.server.<name>` 条目；协议种类不同 |

刻意不提供代码级 instance/server option 钩子：配置能表达的，文件是唯一路径。

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`example-basic`](example-basic/) | 不接注册中心的一个 server：集中式（单个 `RegisterFunc` 按 `name` 分发）+ 注入 bean，应用名与 module 来自原生文件；业务错误、consumer 超时与 Triple metadata |
| [`example-classic-dubbo`](example-classic-dubbo/) | 经典 Dubbo/Hessian2 与 Java 互操作路径：Java 风格点分接口名、etcd 发现、Go 消费方 |
| [`example-discovery-etcd`](example-discovery-etcd/) | Triple + etcd 发现：provider/consumer 两个进程 |
| [`example-discovery-nacos`](example-discovery-nacos/) | Triple + Nacos 发现：provider/consumer 两个进程，消费方按 interface 与 group 解析 |
| [`example-discovery-polaris`](example-discovery-polaris/) | Triple + Polaris 发现：provider/consumer 两个进程 |
| [`example-jsonrpc`](example-jsonrpc/) | JSON-RPC 协议：普通结构体直接 JSON 编解码，任何 HTTP/JSON 客户端都能调；etcd 发现 + Go 消费方 |
| [`example-observability-stack`](example-observability-stack/) | 完整可观测后端：Triple + etcd 配 Prometheus、Jaeger、Loki/Promtail；唯一保留真实栈的示例 |
| [`example-rest`](example-rest/) | REST 协议：两侧都用 `RestServiceConfig` 把方法映射到 HTTP 路由；etcd 发现，消费方不写地址 |
| [`example-multi-server-per-server`](example-multi-server-per-server/) | 一个 instance 服务两个不同协议的 server，各自用 `register-func` 选中具名 `RegisterFunc`（分散式），tri 协议在原生文件里调优；说明为什么不同协议种类可以共存 |
| [`example-multi-server-dispatch`](example-multi-server-dispatch/) | 集中式：一个 instance、两个不同协议的 server，由一个 `RegisterFunc` 按条目名分发；服务与上例相同，但不写 `register-func` |
| [`example-stream`](example-stream/) | Triple 三种流式模式：服务端流 `Count`、客户端流 `Sum` 与双向流 `Talk`；生成的 `MethodInfo` 表负责分发 |
| [`example-tls`](example-tls/) | 双向 TLS 的 Triple 服务，TLS 由原生 `dubbogo.yaml` 的 `tls_config` 配置；证书在启动时生成，不出示证书的客户端被拒绝 |
| [`example-retry`](example-retry/) | 默认 failover cluster 与 `client.WithClientRetries`：同一处理器在 retries=2 时第三次成功，retries=0 时第一次即失败 |
| [`example-discovery-zookeeper`](example-discovery-zookeeper/) | 经原生 `conf/dubbogo.yaml` 配置的 ZooKeeper 服务发现；消费方建在同一个注入的 instance 上（`consumer:` 默认值生效），不配地址、按 interface 与 group 解析 |
| [`example-observability`](example-observability/) | RPC 指标与 span，由原生 `dubbogo.yaml` 的 `metrics` + `otel.tracing` 配置；`check.sh` 断言 Prometheus 计数与刷出的 stdout span |

## 生命周期

非法地址或无法解析的配置文件在构造期失败。`Run` 在收到就绪信号后开始服务。dubbo-go 的
`*server.Server` 没有 `Stop`：`Serve` 阻塞在一个无界 select 上，dubbo-go 的优雅关闭由它自己的
OS 信号处理器驱动（`NewServer` 安装）。因此 `Stop` 只让 `Run` 返回、让 Go-Spring 完成关闭；
监听端口在进程退出时释放。

## 需要知道的边界

- **同一协议种类最多一个被服务的 server。** dubbo-go 把内部 health 与 reflection 服务导出到按
  **协议种类名** 索引的进程级全局 map，因此第二个同种类 server 会在启动时报
  `service already defined`。不同种类（`tri` + `dubbo`）可以并存。
- **provider/consumer 配置作用于整个 instance。** per-server 的差异只有协议种类和注册的服务；
  刻意没有 per-server 的原生 option 钩子。
- **优雅关闭归 dubbo-go。** `NewServer` 会安装 dubbo-go 的信号处理器，它走完自己的排水步骤后调用
  `os.Exit`；通过文件里的 `shutdown:` 块配置。
- **每次调用的超时会被覆盖。** `client.WithCallRequestTimeout` 设置的是调用附件，Triple 的
  `parseAttachments` 会用 URL 上的超时把它替换掉；超时要配在 consumer 层
  （`client.WithClientRequestTimeout`）。
- **两个 name。** `spring.dubbo.global.name`（或原生文件里的 `application.name`）是 dubbo 应用名；
  `spring.dubbo.server.<name>` 里的 `${name}` 是 Go-Spring 的 server 名（bean 为 `dubbo.<name>`，
  同时是 protocol config ID）。
