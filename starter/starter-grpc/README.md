# starter-grpc

[English](README.md) | [中文](README_CN.md)

Runs gRPC inside a Go-Spring application in two directions from one module: a
server starter and a client dialer starter. Each sub-package is its own starter
with its own component and bean seam; an application imports only the
direction(s) it uses.

| Sub-package | Keys | What it provides |
| --- | --- | --- |
| [`server`](server/README.md) | `spring.grpc.<name>` | one `gs.Server` bean per entry, assembled by the `Server` bean named after the entry; the starter owns the listener lifecycle and exports the standard `*grpc.Server` assembly (sizes, keepalive, TLS) |
| [`client`](client/README.md) | none — addressed by `Dial` arguments | the `grpc-client` dialer bean: `Client.Dial` opens a gRPC connection whose resolver + picker run this module's discovery and load-balancing chain, governed under `grpc:<service>` |

```bash
go get go-spring.org/starter-grpc
```

```go
import _ "go-spring.org/starter-grpc/server" // grpc-server component
import _ "go-spring.org/starter-grpc/client" // grpc-client bean
```
