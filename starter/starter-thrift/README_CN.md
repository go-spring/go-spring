# starter-thrift

[English](README.md) | [中文](README_CN.md)

`starter-thrift` 把 Thrift `TSimpleServer` 接到 Go-Spring 的 server 生命周期上。它是 component 而不是
叶子 starter：不声明 `init()`、不注册 bean、不给 processor 包任何中间件。应用用 `StarterThrift.NewServer`
构造 server，传入自己的 `thrift.TProcessor`（生成的，或生成的加上应用自己的装饰器），然后自己把结果
导出为 `gs.Server`。

```go
import StarterThrift "go-spring.org/starter-thrift"

func init() {
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.thrift.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.thrift.server.addr"))
}

// NewServer 从 ${spring.thrift.server} 构造 server 并绑定 processor。
func NewServer(cfg StarterThrift.Config) (*StarterThrift.Server, error) {
	return StarterThrift.NewServer(cfg, proto.NewEchoServiceProcessor(&EchoService{}))
}
```

## 配置

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `spring.thrift.server.addr` | —（必填） | 监听地址；不配置则 server 不启动 |
| `spring.thrift.server.client-timeout` | `0` | 每连接的客户端 socket 超时（`0` = 不超时） |
| `spring.thrift.server.protocol` | `binary` | 线协议：`binary` / `compact` / `json` / `header` |
| `spring.thrift.server.transport` | `none` | 传输层包装：`none`（裸 socket）/ `buffered` / `framed` |
| `spring.thrift.server.buffer-size` | `4096` | `buffered` 的缓冲大小、`framed` 的最大帧大小 |
| `spring.thrift.server.tls.enabled` | `false` | 是否以 TLS 提供服务 |
| `spring.thrift.server.tls.cert-file` | | 服务端证书 |
| `spring.thrift.server.tls.key-file` | | 服务端私钥 |
| `spring.thrift.server.tls.ca-file` | | 信任的客户端 CA；设置后要求客户端证书（mTLS） |

协议和传输层必须与客户端一致，不一致会破坏线上数据。

## 生命周期

`NewServer` 在构造期校验协议和传输层名字。`Run` 组装 `TSimpleServer` 并在收到就绪信号后调用
`Serve`（监听器在那之后才绑定，所以端口冲突在启动期就失败）； `Stop` 中断 accept 循环并等待在途连接
处理完。

## 哪些东西归应用

恢复、链路追踪、指标、访问日志和治理（限流、放火）都不内置。需要的话包住传进来的
`thrift.TProcessor`（`thrift.WrapProcessor` 与 `thrift.ProcessorMiddleware`），或者加到生成的 handler 里。
