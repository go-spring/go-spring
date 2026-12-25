# httpserver

[English](README.md) | [中文](README_CN.md)

`httpserver` 持有各个 HTTP server starter 共用的监听与传输配置。把
`TransportConfig` 匿名嵌入 starter 的 `Config`，字段就会绑定在同一层：

```go
type Config struct {
	httpserver.TransportConfig
	Driver string `value:"${driver:=}"`
}
```

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `Addr` | 必填 | 监听地址，为空时在绑定阶段报错。 |
| `ReadTimeout` | `5s` | 读超时；在 `net/http` 里也限制读取请求头的时间。 |
| `WriteTimeout` | `5s` | 写超时。 |
| `IdleTimeout` | `60s` | 空闲连接超时。 |
| `TLS` | 关闭 | 服务端 TLS；配置 `ca-file` 后会要求并校验客户端证书。 |

这些标签都不带框架前缀，所以配置条目沿用原来的扁平键，例如
`spring.http.<name>.addr`、`spring.http.<name>.read-timeout` 和
`spring.http.<name>.tls.*`。
