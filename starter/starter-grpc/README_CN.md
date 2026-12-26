# starter-grpc

[English](README.md) | [中文](README_CN.md)

在一个 module 里从两个方向运行 gRPC：server starter 和 client dialer
starter。每个子包都是独立 starter，有自己的 component 和 bean 缝；应用只导入自己
用到的方向。

| 子包 | 键 | 提供内容 |
| --- | --- | --- |
| [`server`](server/README_CN.md) | `spring.grpc.<name>` | 每个条目一个 `gs.Server` bean，由与条目同名的 `Server` bean 装配；starter 负责监听与停机生命周期，并导出标准的 `*grpc.Server` 装配（大小、keepalive、TLS） |
| [`client`](client/README_CN.md) | 无——由 `Dial` 参数寻址 | `grpc-client` dialer bean：`Client.Dial` 建立 gRPC 连接，其 resolver + picker 走本 module 的发现与负载均衡链，按 `grpc:<service>` 接受治理 |

```bash
go get go-spring.org/starter-grpc
```

```go
import _ "go-spring.org/starter-grpc/server" // grpc-server component
import _ "go-spring.org/starter-grpc/client" // grpc-client bean
```
