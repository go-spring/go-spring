# starter-grpc

[English](README.md) | [中文](README_CN.md)

Runs gRPC inside a Go-Spring application in two directions from one module: a
server starter and a §2.2 config-driven client starter. The server sub-package
registers the `grpc-server` component; the client sub-package registers the
`grpc-client` component. An application imports only the direction(s) it uses.

| Sub-package | Keys | What it provides |
| --- | --- | --- |
| [`server`](server/README.md) | `spring.grpc.<name>` | one `gs.Server` bean per entry, assembled by the `Server` bean named after the entry; the starter owns the listener lifecycle and exports the standard `*grpc.Server` assembly (sizes, keepalive, TLS) |
| [`client`](client/README.md) | `spring.grpc-client.<name>` | one `*Client` bean per entry (embeds `*grpc.ClientConn`): a discovery-routed entry registers its load-balancing chain at construction and runs every unary RPC through its governance executor |

```bash
go get go-spring.org/starter-grpc
```

```go
import _ "go-spring.org/starter-grpc/server" // grpc-server component
import _ "go-spring.org/starter-grpc/client" // grpc-client component
```
