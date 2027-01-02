# starter-dubbo

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 dubbo-go：一个进程级 `dubbo.Instance`，每个配置条目一个
server。dubbo-go 自己能理解的一切——注册中心、配置中心、provider/consumer 默认值、协议调优——
都来自同一份原生 `dubbogo.yaml`；Go-Spring 只决定有哪些 server、监听在哪里，每个 server 的服务由应用的
`Server` bean 注册。设计说明见包文档
（`go doc go-spring.org/starter-dubbo`）。

## 快速开始

```go
type apiServer struct {
	asm  *StarterDubbo.Assembly // 标准装配就在这个 bean 上
	repo *Repo
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, runtime *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	return instance, greet.RegisterGreetServiceHandler(instance.Native, &GreetServiceImpl{repo: s.repo})
}

func init() {
	gs.Provide(func(asm *StarterDubbo.Assembly, repo *Repo) StarterDubbo.Server { return &apiServer{asm, repo} }).Name("api")
}
```

```properties
spring.dubbo.global.config-file=conf/dubbogo.yaml

spring.dubbo.server.api.addr=127.0.0.1:20000
spring.dubbo.server.api.protocol=tri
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
| `spring.dubbo.global.config-file` | —（必填） | 原生 `dubbogo.yaml` 的路径。应用身份（`application.name` 必填）与 TLS（`tls_config`）都由该文件持有，没有 `spring.dubbo.*.tls` 键 |

### `spring.dubbo.server.<name>` —— 一个 server

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.dubbo.server.<name>.addr` | —（必填） | 监听地址 `host:port` |
| `spring.dubbo.server.<name>.protocol` | —（必填） | dubbo 协议：`tri`、`dubbo`、`jsonrpc` 或 `rest` |

server bean 名为 `<name>`；协议配置的 map key 是条目写的协议种类（`protocol`），与 `dubbogo.yaml` 里 `protocol-ids` 的值一致。

## 原生 `dubbogo.yaml`

文件的 `dubbo:` 块直接反序列化进 dubbo-go 的 `InstanceOptions`——没有逐字段翻译，也没有
Go-Spring 镜像。

文件里的协议按种类作用于 server：条目写 `protocol=tri`，就使用文件里 `tri` 的协议配置；
端点（addr）仍由条目提供，协议的 map key 用条目写的协议种类。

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

- 构造期读一次；文件缺失或格式错误会让启动失败。dubbo-go 的 active-profile、`${...}`
  占位符与热重载不生效。
- `application.name` 必填；starter 不提供应用身份的属性镜像。
- 键名等于该种类的条目优先于仅仅 `name:` 相同的条目；只有两个条目都仅靠 `name:` 声明同一种类时
  才在构造期报错，而不是随机挑一个。
- `provider.services:` 提供按服务默认值，按 handler 的 reference name 或 `interface` 字段匹配；
  `server.With...` 传入的选项优先。它只提供默认值，不负责把实现绑定到接口——绑定留在代码里。

## 装配 server

`Server` 是唯一的代码接缝：

```go
type Server interface {
	Build(ctx context.Context, name string, config ServerConfig, runtime *inbound.Runtime) (*Instance, error)
}
```

它按条目调用一次，拿到条目名与 `ServerConfig`，返回可直接服务的 server；starter 再把它包成条目的
`ServerStarter`，由它负责生命周期。每个条目 `spring.dubbo.server.<name>` 必须有且只有一个 `Server` bean，
名字就是 `<name>`；没有就构造失败。没有选择键。starter 注册 `*Assembly` bean，它上面的 [Assembly.NewServer]
就是标准装配——共享 instance、本条目的协议、文件里的 provider 默认值，不注册任何服务。`Server` 是 bean，
所以它注入 `*Assembly`，服务需要什么它就能注入什么。服务在 `Instance.Native` 上注册，所以 group/version、
集群、负载均衡、重试、序列化、accesslog、tps/execute limit、token、auth、filter 等服务级配置都在注册时传。

两种定制形态：

- **在默认之上加。** 注入 `*Assembly` bean，调 `asm.NewServer(name, c)`，再在 `instance.Native` 上注册服务。
  快速开始就是这个形态。
- **替换 server option。** 同一个调用带上原生 `server.Option`——`asm.NewServer(name, c, opts...)`——再在结果上
  注册服务。

服务不同的 server 是另一个 `Server` bean（`examples/multi-server-different-routes`），绝不是按传入的 name 分支——
`scripts/check-driver-name.sh` 会拒绝。

## 客户端

starter 提供唯一的进程级 `*client.Client`，与 instance 使用同一份文件，因此 `consumer:`、
注册中心与 TLS 对所有 reference 生效。由你自己把它变成 typed stub；每个 reference 一个 bean，
Dial 只发生一次：

```go
gs.Provide(greet.NewGreetService)   // *client.Client 自动注入
```

需要独立参数的 reference 用 wrapper 构造函数：

```go
gs.Provide(func(cli *client.Client) (greet.GreetService, error) {
	return greet.NewGreetService(cli, client.WithProtocol("dubbo"), client.WithRetries(0))
})
```

reference 级参数是代码，不是配置。

## 能力覆盖

| Dubbo 能力 | 在 Go-Spring 里怎么用 |
| --- | --- |
| application、registries、config-center、metadata-report、metrics、otel tracing、TLS（`tls_config`）、shutdown、logger、router、provider/consumer 默认值、custom、profiles | 原生 `dubbogo.yaml` |
| 协议调优（triple keep-alive、消息大小、协议参数） | 文件里的 `protocols:`，按条目的协议种类匹配 |
| 端点与 protocol id | `spring.dubbo.server.<name>.addr/protocol` |
| 服务注册与服务级配置（group、version、集群、负载均衡、重试、序列化、accesslog、tps/execute limit、token、auth、filter） | `Server` bean → `instance.Native.Register(..., server.With...)` |
| 单个 server 的原生 server option | `Server` bean 里的 `asm.NewServer(name, c, opts...)` |
| 消费方 / 客户端 | 注入 starter 的 `*client.Client`，再 `gs.Provide(greet.NewGreetService)`——每个服务一个 typed reference bean，Dial 只发生一次 |
| reference 级参数（protocol、group、version、retries） | 应用的 wrapper 构造函数里传 `client.With...`；是代码，不是配置 |
| 一个进程多个 server | 每个 server 一个 `spring.dubbo.server.<name>` 条目；协议种类不同 |

## 配置中心

`config-center:` 归 dubbo-go：配置中心在 `dubbo.NewInstance` 期间读取，对它所承载的每个字段
都优先于本地文件。

- `spring.dubbo.*` 决定有哪些 server、监听在哪里。
- 文件（以及透过文件的配置中心）决定 instance 与 RPC 级 provider/consumer 默认值。
- 同一个配置不要两边都写：配置中心无法覆盖 `spring.dubbo.*`。

server 读的是 live `InstanceOptions`，因此配置中心应用的 provider 与协议覆盖会到达 server。
见 [`examples/config-center`](examples/config-center/)。

## 插件

dubbo-go 的扩展模型是**代码注册能力、配置按名字选择**：调用
`common/extension.SetXxx(name, factory)`，再在 `dubbogo.yaml` 里引用这个 `name`
（`provider.filter`、`cluster`、`loadbalance`、协议或 registry id……）。内置实现已经由
starter 导入的 `imports` 包注册好。

不同插件的差别在于**名字在什么时候被解析**，这决定了工厂闭包能否捕获 Go-Spring 的 bean：

| 插件类型 | 解析时机 | 从哪里注册 |
| --- | --- | --- |
| provider filter、cluster、load balance、router | 每次调用 / Export（`Serve` 内）时 | `Server` bean 或任意 bean 构造器；可以捕获注入的 bean |
| consumer filter | `Dial`/Refer 期间，构建 reference filter 链时 | reference 依赖的任意 bean；可以捕获注入的 bean |
| registry、config center、metadata report、otel exporter、logger | `dubbo.NewInstance` 构建 instance 期间 | 包 `init()`；拿不到注入依赖 |

`provider.filter` 和 `consumer.filter` 都会**替换**各自的默认 filter 列表，而不是追加；需要的
内置 filter 要写在同一个值里。见 [`examples/provider-filter`](examples/provider-filter/) 与
[`examples/client-filter`](examples/client-filter/)。

## 日志

starter 只记录生命周期事件——启动、失败、关闭中（shutting down）为 info。RPC 侧的一切日志归 dubbo-go，
由文件的 `logger:` 块配置，与 Go-Spring 的日志设置完全独立；指标与追踪同理（`metrics:`、`otel:`）。
需要关联时，在应用代码里从 handler 的 `ctx` 读取 trace 上下文。

```yaml
dubbo:
  logger:
    level: warn
    format: json
    appender: console
```

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`examples/basic`](examples/basic/) | 不接注册中心的一个 server：带注入依赖的 `Server` bean，应用名与 module 来自原生文件；业务错误、consumer 超时与 Triple metadata |
| [`examples/classic-dubbo`](examples/classic-dubbo/) | 经典 Dubbo/Hessian2 与 Java 互操作路径：Java 风格点分接口名、etcd 发现、Go 消费方 |
| [`examples/client-filter`](examples/client-filter/) | 在 reference 依赖的 bean 里用 `extension.SetFilter` 注册自定义 consumer filter，由注入的 bean 构造，再由 `consumer.filter` 选中；使用 starter 的 `*client.Client`，并说明直连 reference 必须在对端监听后再 Dial |
| [`examples/config-center`](examples/config-center/) | 只由 dubbo-go 配置中心（ZooKeeper）提供的 provider 默认值：服务 group 写入中心，经 live instance options 到达 server，并出现在导出 URL 中；展示 `spring.dubbo.*` 与 dubbo-go 配置的边界 |
| [`examples/discovery-etcd`](examples/discovery-etcd/) | Triple + etcd 发现：provider/consumer 两个进程 |
| [`examples/discovery-nacos`](examples/discovery-nacos/) | Triple + Nacos 发现：provider/consumer 两个进程，消费方按 interface 与 group 解析 |
| [`examples/discovery-polaris`](examples/discovery-polaris/) | Triple + Polaris 发现：provider/consumer 两个进程 |
| [`examples/jsonrpc`](examples/jsonrpc/) | JSON-RPC 协议：普通结构体直接 JSON 编解码，任何 HTTP/JSON 客户端都能调；etcd 发现 + Go 消费方 |
| [`examples/observability-stack`](examples/observability-stack/) | Triple + etcd 发现，原生 `dubbogo.yaml` 打开 metrics（Prometheus 格式）与 otel tracing（stdout exporter），日志写 JSON 文件；两个进程、批量调用，把可观测配置与注册发现放在一起演示（不依赖外部后端；真实后端栈见 `starter-otel/examples/observability-stack`） |
| [`examples/rest`](examples/rest/) | REST 协议：两侧都用 `RestServiceConfig` 把方法映射到 HTTP 路由；etcd 发现，消费方不写地址 |
| [`examples/multi-server-different-routes`](examples/multi-server-different-routes/) | 一个 instance 服务两个不同协议的 server，各自由与条目同名的 `Server` bean 装配，tri 协议在原生文件里调优；说明为什么不同协议种类可以共存 |
| [`examples/router`](examples/router/) | 从配置中心读取的条件路由规则：一个方法正常调用，另一个被路由到空集合而失败；说明路由依赖注册中心，以及为什么要注意 `consumer.retries: 0` |
| [`examples/stream`](examples/stream/) | Triple 三种流式模式：服务端流 `Count`、客户端流 `Sum` 与双向流 `Talk`；生成的 `MethodInfo` 表负责分发 |
| [`examples/tls`](examples/tls/) | 双向 TLS 的 Triple 服务，TLS 由原生 `dubbogo.yaml` 的 `tls_config` 配置；证书在启动时生成，不出示证书的客户端被拒绝 |
| [`examples/retry`](examples/retry/) | 默认 failover cluster 与 `client.WithRetries`：同一处理器在 retries=2 时第三次成功，retries=0 时第一次即失败 |
| [`examples/discovery-zookeeper`](examples/discovery-zookeeper/) | 经原生 `conf/dubbogo.yaml` 配置的 ZooKeeper 服务发现；消费方建在同一个注入的 instance 上（`consumer:` 默认值生效），不配地址、按 interface 与 group 解析 |
| [`examples/provider-filter`](examples/provider-filter/) | 在 `Server` bean 里用 `extension.SetFilter` 注册自定义 provider filter，由注入的 bean 构造，再由原生文件的 `provider.filter` 选中；说明哪些插件能吃依赖注入、哪些必须从 `init()` 注册 |
| [`examples/observability-config`](examples/observability-config/) | RPC 指标与 span，由原生 `dubbogo.yaml` 的 `metrics` + `otel.tracing` 配置；示例在进程内断言 Prometheus 计数，`check.sh` 断言刷出的 stdout span 与端口释放 |

## 生命周期

非法地址、无法解析的配置文件，或 `Server` bean 返回错误，都在构造期失败。
`Run` 在收到就绪信号后开始服务；不能提前监听（dubbo-go 没有 listener 注入口）。`tri` 协议的
绑定失败只记驱动日志、仍会报就绪（见 `KNOWN_ISSUES.md`）；`dubbo`/`grpc` 协议的绑定失败在
`Serve` 协程里 panic，starter 把它 recover 成 `Run` 返回错误。

dubbo-go 的 `*server.Server` 没有 `Stop`：`Serve` 阻塞在一个无界 select 上，因此 `Stop` 只
`close(done)` 让 `Run` 返回，由 Go-Spring 完成关闭；监听端口在进程退出时释放。

Go-Spring 自己处理进程信号与关闭顺序：server 和 client 构造时 starter 都把 shutdown 块的
`internal-signal` 关掉（`ShutdownConfig.InternalSignal=false`，覆盖 `dubbogo.yaml` 里的
`shutdown.internal-signal`），所以 dubbo-go 不会安装自己的信号处理器，也不会 `os.Exit(0)`。
代价是 dubbo-go 的排空步骤（注销注册中心、默认 3s+3s 等待、RejectRequest、销毁协议、trace flush
回调）不会执行；需要刷 exporter 或做清理的进程自己调用需要的 dubbo-go 回调。只关
`internal-signal`，shutdown 块其余字段保持文件里的值。

## 需要知道的边界

- **同一协议种类最多一个被服务的 server。** dubbo-go 把内部 health 与 reflection 服务导出到按
  **协议种类名** 索引的进程级全局 map，因此第二个同种类 server 会在启动时报
  `service already defined`。不同种类（`tri` + `dubbo`）可以并存。
- **哪些文件块真正生效。** `protocols` 与 `provider` 会转发给每个 server（`provider` 是显式转发，
  因为 dubbo-go 的 `Instance.NewServer` 自己不会转发）；`consumer` 转发给每个 client。
  `application`、`registries`、`config-center`、`metadata-report`、`metrics`、`otel`、`tls_config`、
  `shutdown`、`logger`、`router`、`custom` 在 instance 构建时全局生效。`profiles`、
  `event-dispatcher-type`、`cache_file` 在 dubbo-go 的 code-first `Instance` API 里没有消费者：
  文件里能写，但不产生效果。
- **provider/consumer 配置作用于整个 instance。** per-server 的差异只有协议种类、注册的服务，以及 `Server` bean
  传给 `Assembly.NewServer` 的 `server.Option`。
- **路由依赖注册中心。** 条件路由从配置中心读规则、过滤注册中心里的 invoker；直连 URL 没有目录
  可过滤。consumer 重试会掩盖路由失败，观察路由时把 `consumer.retries` 设为 0。
- **每次调用的超时会被覆盖。** `client.WithCallRequestTimeout` 设置的是调用附件，Triple 的
  `parseAttachments` 会用 URL 上的超时把它替换掉；超时要配在 consumer 层
  （`client.WithClientRequestTimeout`）。
- **配置中心的首次读取不会重试。** dubbo-go 在 `dubbo.NewInstance` 构建 instance 时只读一次配置中心；
  失败时记一条 WARN，然后只用本地文件继续，之后也不会重新读取。Nacos 2.x 客户端在 gRPC 通道未就绪时
  会撞上：要暴露 9848（以及 9849），并让启动等待一次真实的配置读取，而不是只看 HTTP readiness。
  ZooKeeper 没有这个竞态。
- **两个 `name`。** 原生文件里的 `application.name` 是 dubbo 应用名；
  `spring.dubbo.server.<name>` 里的 `<name>` 是 Go-Spring 的 server 名（`Server` bean 为 `<name>`）；
  协议配置的 map key 是条目写的 `protocol` 种类，不是 `<name>`。
