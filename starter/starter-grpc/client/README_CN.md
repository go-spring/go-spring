# starter-grpc/client

[English](README.md) | [中文](README_CN.md)

`starter-grpc` 的出向（client）半边：名为 `grpc-client` 的 `Client` dialer
bean，其 `Dial` 建立的 gRPC 连接底层走本 module 的服务发现 resolver 与负载均衡 picker。

## 用法

```go
import StarterGRPCClient "go-spring.org/starter-grpc/client"

type Service struct {
    Client *StarterGRPCClient.Client `autowire:"grpc-client"`
}

conn, err := s.Client.Dial("echo", "", grpc.WithTransportCredentials(insecure.NewCredentials()))
```

- **寻址** — `Dial(service, backend, opts...)` 拨号发现服务名 `service`；`backend`
  指定 discovery 后端 bean 名（留空或 `default` 使用默认后端）。scheme 为
  `gsdiscovery:///`。
- **治理** — 每条连接注册在标签 `grpc:<service>` 下（[`GovernLabel`](client.go)）；
  端点选择与摘除跟随该标签推送的治理规则。
- **gRPC 选项** — `opts` 最后传给 `grpc.NewClient`，应用可覆盖 starter 的任何设置，
  包括 service config。
- **延迟连接** — 与 `grpc.NewClient` 一样，`Dial` 返回时不建立连接；gRPC 在首次 RPC
  或显式 `Connect` 时连接。

示例：[`examples/basic`](examples/basic)、[`examples/discovery`](examples/discovery)、
[`examples/governance`](examples/governance)。
