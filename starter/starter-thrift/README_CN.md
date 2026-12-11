# starter-thrift

[English](README.md) | [中文](README_CN.md)

`starter-thrift` 把每个 `${spring.thrift.<name>}` 条目变成一个 Thrift server bean，并导出为 `gs.Server`。
starter 不注册任何服务、不装任何拦截器或中间件：整个装配归 `Driver`。内置的 `DefaultDriver` 是标准装配
（配置的地址和线上格式设置，不绑定 processor）；应用需要注册服务或加原生 option 时，提供自己的 `Driver` bean。

```go
import StarterThrift "starter-thrift"

type apiDriver struct {
	StarterThrift.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterThrift.Config) (*StarterThrift.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svr.SetProcessor(proto.NewEchoServiceProcessor(&EchoService{}))
	return svr, nil
}

func init() {
	gs.Provide(func() StarterThrift.Driver { return apiDriver{} }).Name("thriftApiDriver")
}
```

```properties
spring.thrift.api.addr=:9292
spring.thrift.api.driver=thriftApiDriver
```

## 配置

按实例，前缀 `spring.thrift.<name>`：

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.thrift.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `spring.thrift.<name>.driver` | — | 装配该实例的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean |
| `spring.thrift.<name>.addr` | —（必填） | 监听地址；不配置则 server 不启动 |
| `spring.thrift.<name>.client-timeout` | `0` | 每连接的客户端 socket 超时（`0` = 不超时） |
| `spring.thrift.<name>.protocol` | `binary` | 线协议：`binary` / `compact` / `json` / `header` |
| `spring.thrift.<name>.transport` | `none` | 传输层包装：`none`（裸 socket）/ `buffered` / `framed` |
| `spring.thrift.<name>.buffer-size` | `4096` | `buffered` 的缓冲大小、`framed` 的最大帧大小 |
| `spring.thrift.<name>.tls.enabled` | `false` | 是否以 TLS 提供服务 |
| `spring.thrift.<name>.tls.cert-file` | | 服务端证书 |
| `spring.thrift.<name>.tls.key-file` | | 服务端私钥 |
| `spring.thrift.<name>.tls.ca-file` | | 信任的客户端 CA；设置后要求客户端证书（mTLS） |

协议和传输层必须与客户端一致，不一致会破坏线上数据。

## 定制 Driver

- **追加**：嵌入 `DefaultDriver`（或调用 `DefaultDriver.CreateServer`），再通过 `Server.SetProcessor` 绑定 processor。
- **替换**：用自己构建的 processor（可加装饰）通过 `StarterThrift.NewServer(cfg, processor)` 返回。

## 定制 Driver

- **追加**：嵌入 `DefaultDriver`（或调用 `DefaultDriver.CreateServer`），再通过 `Server.SetProcessor` 绑定 processor。
- **替换**：用自己构建的 processor（可加装饰）通过 `StarterThrift.NewServer(cfg, processor)` 返回。

## 生命周期

未知的 protocol 或 transport 在构造期失败。`Run` 在就绪信号前绑定监听器（端口冲突或 TLS 配置错误在那里失败），收到信号后开始服务；`Stop` 用 `TSimpleServer.Stop` 中断 accept 循环并等待在途连接。Driver 没绑定 processor 的实例在 Run 时失败。

## 哪些东西归应用

processor 中间件（日志、恢复、追踪、指标）、processor 本身和治理都不内置。需要的话在自己的 Driver 里加。
