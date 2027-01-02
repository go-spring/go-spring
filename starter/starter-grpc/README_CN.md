# starter-grpc

[English](README.md) | [中文](README_CN.md)

在一个 module 里从两个方向运行 gRPC：server starter 和 config-driven client
starter。server 子包注册 `grpc-server` component；client 子包注册 `grpc-client`
component。应用只导入自己用到的方向。

| 子包 | 键 | 提供内容 |
| --- | --- | --- |
| [`server`](server/README_CN.md) | `spring.grpc.<name>` | 每个条目一个 `gs.Server` bean，由与条目同名的 `Server` bean 装配；starter 负责监听与停机生命周期，并导出标准的 `*grpc.Server` 装配（大小、keepalive、TLS） |
| [`client`](client/README_CN.md) | `spring.grpc-client.<name>` | 每个条目一个 `*Client` bean（内嵌 `*grpc.ClientConn`）：发现路由的条目构造期注册负载均衡链，一元 RPC 经条目 executor 受治理 |

```bash
go get go-spring.org/starter-grpc
```

```go
import _ "go-spring.org/starter-grpc/server" // grpc-server component
import _ "go-spring.org/starter-grpc/client" // grpc-client component
```
