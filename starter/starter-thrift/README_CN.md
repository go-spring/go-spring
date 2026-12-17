# starter-thrift

[English](README.md) | [中文](README_CN.md)

`starter-thrift` 把每个 `${spring.thrift.<name>}` 条目变成一个导出的 `gs.Server` 的 Thrift server bean。
starter 拥有 server 生命周期(监听、线上格式设置、TLS)并构造标准装配;应用提供一个 `Driver` bean,
装配每个 server 并绑定自己的 processor。

```go
import StarterThrift "go-spring.org/starter-thrift"

type apiDriver struct{ svc *EchoService }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterThrift.Config) (*StarterThrift.Server, error) {
	s, err := StarterThrift.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.SetProcessor(proto.NewEchoServiceProcessor(d.svc))
	return s, nil
}

func init() {
	gs.Provide(func(svc *EchoService) StarterThrift.Driver { return &apiDriver{svc} }).Name("api")
}
```

```properties
spring.thrift.api.addr=:9292
spring.thrift.api.driver=api
```

## 配置

族级,`spring.thrift` 下:

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `default-driver` | — | 没写自己 `driver` 的条目都用的 `Driver` bean。在基线里写一次,不用逐条目写 |

逐实例,`spring.thrift.<name>` 下:

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `driver` | `spring.thrift.default-driver` | 装配本实例的 `Driver` bean 名。空表示容器里唯一的那个 `Driver` bean——在内建 `DefaultDriver` 是唯一一个时成立;出现多个时空键是歧义错误,需指名 |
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

## 装配 server

`Driver` 是唯一的代码接缝:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

它每个条目被调用一次,拿到条目名和 `Config`,返回可直接服务的 server。starter 无条件注册内建的
`DefaultDriver`——校验过的线上设置,不绑 processor。应用贡献自己的 `Driver` bean,由条目的 `driver`
键选中;driver 是 bean,所以 processor 需要什么它就能注入什么。

原生 `TSimpleServer` 在 `Run` 里按 `Config` 构建,所以除了 processor 没什么可替换的:driver 通过
`Server.SetProcessor` 绑定自己的,已绑定的可通过 `Server.Processor` 取出来再包一层。落在
`DefaultDriver` 上的 server 没有 processor,在 `Run` 时失败——可见,而非静默。不要在 driver 里按
`name` 分支——`scripts/check-driver-name.sh` 会拒绝;服务不同 processor 的 server 是另一个 `Driver` bean。

## 生命周期

未知的 protocol 或 transport 在构造期失败。`Run` 在就绪信号前绑定监听器(端口冲突或 TLS 配置
错误在那里失败),收到信号后开始服务;`Stop` 用 `TSimpleServer.Stop` 中断 accept 循环并等待
在途连接。

## 归应用负责的部分

processor 中间件(日志、恢复、追踪、指标)、processor 本身和治理都不内建。在你的
`Driver` 里加。
