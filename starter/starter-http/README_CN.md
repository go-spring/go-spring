# starter-http

[English](README.md) | [中文](README_CN.md)

在一个 module 里从两个方向运行 Go `net/http`：server starter 和声明式 client
starter。每个子包都是独立 starter，有自己的键族、component 和 bean 缝；应用只导入
自己用到的方向。

| 子包 | 键族 | 提供内容 |
| --- | --- | --- |
| [`server`](server/README_CN.md) | `spring.http.<name>` | 每个条目一个 `gs.Server` bean，由与条目同名的 `Server` bean 装配；外加 `net/http` 安全中间件套件（`Authenticate` / `Authorize` / `CORS` / `CSRF`） |
| [`client`](client/README_CN.md) | `spring.http-client.<name>` | 声明式 HTTP 客户端：每个条目一个 transport 挂在 `httpclt.DoRequest` 后面，带服务发现 + 负载均衡 + 韧性 + 链路追踪透传 |

```bash
go get go-spring.org/starter-http
```

```go
import _ "go-spring.org/starter-http/server" // http-server component
import _ "go-spring.org/starter-http/client" // http-client component
```
