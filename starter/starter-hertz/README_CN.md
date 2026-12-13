# starter-hertz

[English](README.md) | [中文](README_CN.md)

`starter-hertz` 把每个 `${spring.hertz.<name>}` 条目变成一个导出的 `gs.Server` 的 Hertz server bean。
starter 拥有 server 生命周期(监听、超时、TLS)并构造标准装配;应用提供一个 `RegisterFunc` bean,
在引擎上挂自己的路由与中间件。

```go
import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	StarterHertz "go-spring.org/starter-hertz"
)

func init() {
	gs.Provide(func() StarterHertz.RegisterFunc {
		return func(name string, s *StarterHertz.Server) error {
			s.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "pong") })
			return nil
		}
	})
}
```

```properties
spring.hertz.api.addr=:8000
```

一个 `RegisterFunc` bean 可服务所有实例;各实例行为不同时按传入的 `name` 派发。没有 `RegisterFunc`
bean 就不会创建 server。

## 配置

每个实例,位于 `spring.hertz.<name>` 下:

| Key | 默认值 | 说明 |
| --- | --- | --- |
| `register-func` | — | 给本实例挂路由的 `RegisterFunc` bean 名。空表示容器里唯一的那个 `RegisterFunc` bean——只在它唯一时成立;出现多个时空键是歧义错误,需指名 |
| `addr` | — (必填) | 监听地址;不配置就没有实例 |
| `read-timeout` | `5s` | HTTP 读超时(同时约束读 header) |
| `write-timeout` | `5s` | HTTP 写超时 |
| `idle-timeout` | `60s` | keep-alive 空闲超时 |
| `tls.enabled` | `false` | 提供 HTTPS |
| `tls.cert-file` | | 服务端证书 |
| `tls.key-file` | | 服务端私钥 |
| `tls.ca-file` | | 受信客户端 CA;设置后要求客户端证书(mTLS) |

## 注册路由

`RegisterFunc` 拿到活的 `*Server`;通过 `Server.Hertz()` 挂引擎能承接的一切——路由、中间件、
引擎级调优。监听、超时、TLS 仍在 `Config` 里,由 starter 拥有。

## 生命周期

`Run` 在就绪信号后启动 Hertz 引擎(监听器归引擎,端口冲突在那里暴露);`Stop` 调用引擎的
上下文感知 `Shutdown`。

## 归应用负责的部分

恢复、追踪、指标、请求 ID、CORS、压缩、安全头、健康路由与治理都不内建。在你的
`RegisterFunc` 里加。
