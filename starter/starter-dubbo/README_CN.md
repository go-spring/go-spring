# starter-dubbo

[English](README.md) | [中文](README_CN.md)

`starter-dubbo` 把每个 `${spring.dubbo.<name>}` 条目变成一个 dubbo server bean，并导出为 `gs.Server`。
starter 不注册任何服务、不装任何拦截器或中间件：整个装配归 `Driver`。内置的 `DefaultDriver` 是标准装配
——以 `name` 命名的 dubbo-go instance，一个协议绑定到 `addr`，及其 server，不接注册中心。应用需要注册服务或加原生 option 时，提供自己的 `Driver` bean。

```go
import StarterDubbo "go-spring.org/starter-dubbo"

type apiDriver struct {
	StarterDubbo.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	if err := greet.RegisterGreetServiceHandler(svr.Dubbo(), &GreetProvider{}); err != nil {
		return nil, err
	}
	return svr, nil
}

func init() {
	gs.Provide(func() StarterDubbo.Driver { return apiDriver{} }).Name("dubboApiDriver")
}
```

```properties
spring.dubbo.api.addr=127.0.0.1:20000
spring.dubbo.api.driver=dubboApiDriver
```

## 配置

按实例，前缀 `spring.dubbo.<name>`：

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.dubbo.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `spring.dubbo.<name>.addr` | —（必填） | 监听地址 `host:port`；不配置则该实例不存在 |
| `spring.dubbo.<name>.name` | `go-spring` | dubbo 应用名 |
| `spring.dubbo.<name>.protocol` | `tri` | dubbo 协议：`tri`、`dubbo`、`jsonrpc` 或 `rest` |

## 定制 Driver

- **追加**：嵌入 `DefaultDriver`（或调用 `DefaultDriver.CreateServer`），再在 `Server.Dubbo()` 上注册服务。
- **替换**：调用 `Config.InstanceOptions`，追加应用的注册中心、指标、追踪、优雅关闭 option，构建 instance 及其 server 后通过 `StarterDubbo.NewServer(cfg, server)` 返回。

```go
func (d apiDriver) CreateServer(_ context.Context, _ string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	opts, err := c.InstanceOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, dubbo.WithMetrics(metrics.WithPrometheus())) // 任意 dubbo.InstanceOption
	ins, err := dubbo.NewInstance(opts...)
	if err != nil {
		return nil, err
	}
	svr, err := ins.NewServer()
	if err != nil {
		return nil, err
	}
	return StarterDubbo.NewServer(c, svr), nil
}
```

## 示例

| 目录 | 演示什么 |
| --- | --- |
| [`example-basic`](example-basic/) | 一个不接注册中心的实例：由注入了 bean 的 Driver bean 注册 Triple 服务；ADD 与 REPLACE 两种 Driver 形状；业务错误、consumer 超时与 Triple metadata |
| [`example-stream`](example-stream/) | Triple 三种流式模式：服务端流 `Count`、客户端流 `Sum` 与双向流 `Talk`；生成的 `MethodInfo` 表负责分发，示例断言顺序、求和、回显与正常关闭 |
| [`example-tls`](example-tls/) | 双向 TLS 的 Triple 服务：REPLACE driver 追加 `dubbo.WithTLS`，证书在启动时生成，不出示证书的客户端被拒绝 |
| [`example-retry`](example-retry/) | 默认 failover cluster 与 `client.WithClientRetries`：同一处理器在 retries=2 时第三次成功，retries=0 时第一次即失败 |
| [`example-naming-zookeeper`](example-naming-zookeeper/) | 经 ZooKeeper 的服务发现：REPLACE driver 追加 `dubbo.WithRegistry`，消费方不配地址、按 interface 与 group 解析，`check.sh` 在 docker 里启动注册中心 |
| [`example-observability`](example-observability/) | RPC 指标与 span：REPLACE driver 追加 `dubbo.WithMetrics`（Prometheus 端点）与 `dubbo.WithTracing`（stdout exporter）；示例用 HTTP 断言 provider/consumer 计数器，`check.sh` 断言刷出的 span 名 |

## 生命周期

非法地址在构造期失败。`Run` 在收到就绪信号后开始服务。dubbo-go 的 `*server.Server` 没有 `Stop`：
`Serve` 阻塞在一个无界 select 上，dubbo-go 的优雅关闭由它自己的 OS 信号处理器驱动（`NewServer` 安装）。
因此 `Stop` 只让 `Run` 返回、让 Go-Spring 完成关闭；监听端口在进程退出时释放。

## 需要知道的边界

- **一个进程只能有一个真正服务的 server。** dubbo-go 把导出的服务放在进程级全局 map 里，内部 health 与
  reflection 服务又由每个 server 无条件导出、没有按实例区分的 key。配置两个都服务的
  `${spring.dubbo.*}` 条目会在启动时报 `service already defined`。starter 仍按条目创建 bean，但一个进程只服务一个。
- **优雅关闭归 dubbo-go。** `NewServer` 会安装 dubbo-go 的信号处理器，它走完自己的排水步骤后调用
  `os.Exit`。`graceful_shutdown.Init` 是进程级 `sync.Once`，第一个 server 的关闭配置生效；若希望
  Go-Spring 掌管信号，在 REPLACE driver 里传
  `dubbo.WithShutdown(graceful_shutdown.WithoutInternalSignal())` 关掉它。
- **每次调用的超时会被覆盖。** `client.WithCallRequestTimeout` 设置的是调用附件，Triple 的
  `parseAttachments` 会用 URL 上的超时把它替换掉；超时要配在 consumer 层
  （`client.WithClientRequestTimeout`）。
- **其余归应用。** 注册中心、配置中心、元数据上报、指标、链路追踪、filter、dubbo-go 日志和治理
  （限流、放火）都不内置；需要的话在自己的 Driver 里传 `dubbo.InstanceOption`。
- **两个 name。** `spring.dubbo.<name>.name` 是 dubbo 应用名；key 里的 `${name}` 是 Go-Spring 实例名
  （bean 名为 `dubbo.<name>`）。一个进程只服务一个实例，二者通常一致。
