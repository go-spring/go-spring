# starter-thrift

[English](README.md) | [中文](README_CN.md)

`starter-thrift` 把每个 `${spring.thrift.<name>}` 条目变成一个导出的 `gs.Server` 的 Thrift server bean。
starter 拥有 server 生命周期(监听、线上格式设置、TLS)并构造标准装配;应用提供一个 `RegisterFunc`
bean,绑定自己的 processor。

```go
import StarterThrift "go-spring.org/starter-thrift"

func init() {
	gs.Provide(func() StarterThrift.RegisterFunc {
		return func(name string, s *StarterThrift.Server) error {
			s.SetProcessor(proto.NewEchoServiceProcessor(&EchoService{}))
			return nil
		}
	})
}
```

```properties
spring.thrift.api.addr=:9292
```

一个 `RegisterFunc` bean 可服务所有实例;各实例行为不同时按传入的 `name` 派发。没有 `RegisterFunc`
bean 就不会创建 server。

## 配置

每个实例,位于 `spring.thrift.<name>` 下:

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例绑定 processor 的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址;不配置就没有实例 |
| `client-timeout` | `0` | 每连接的客户端 socket 超时(`0` = 不超时) |
| `protocol` | `binary` | 线协议:`binary` / `compact` / `json` / `header` |
| `transport` | `none` | 传输层包装:`none`(裸 socket)/ `buffered` / `framed` |
| `buffer-size` | `4096` | `buffered` 的缓冲大小、`framed` 的最大帧大小 |
| `tls.enabled` | `false` | 是否以 TLS 提供服务 |
| `tls.cert-file` | | 服务端证书 |
| `tls.key-file` | | 服务端私钥 |
| `tls.ca-file` | | 信任的客户端 CA;设置后要求客户端证书(mTLS) |

协议和传输层必须与客户端一致,不一致会破坏线上数据。

## 注册 processor

`RegisterFunc` 拿到活的 `*Server`,通过 `Server.SetProcessor` 绑定要服务的 processor。地址、协议、
传输层和 TLS 仍在 `Config` 里,由 starter 拥有。没绑定 processor 的 `RegisterFunc` 在 `Run` 时
失败;processor 外围的拦截器与策略归应用负责,已绑定的 processor 可通过 `Server.Processor()`
取出来包装。

## 生命周期

未知的 protocol 或 transport 在构造期失败。`Run` 在就绪信号前绑定监听器(端口冲突或 TLS 配置
错误在那里失败),收到信号后开始服务;`Stop` 用 `TSimpleServer.Stop` 中断 accept 循环并等待
在途连接。

## 归应用负责的部分

processor 中间件(日志、恢复、追踪、指标)、processor 本身和治理都不内建。在你的
`RegisterFunc` 里加。
