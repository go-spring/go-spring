# starter-grpc/client

[English](README.md) | [中文](README_CN.md)

The outbound (client) half of `starter-grpc`: a `Client` dialer bean named
`grpc-client` whose `Dial` opens a gRPC connection backed by this module's
discovery resolver and load-balancing picker.

## Usage

```go
import StarterGRPCClient "go-spring.org/starter-grpc/client"

type Service struct {
    Client *StarterGRPCClient.Client `autowire:"grpc-client"`
}

conn, err := s.Client.Dial("echo", "", grpc.WithTransportCredentials(insecure.NewCredentials()))
```

- **Addressing** — `Dial(service, backend, opts...)` dials the discovery service
  name `service`; `backend` names the discovery backend bean (empty or `default`
  uses the default one). The scheme is `gsdiscovery:///`.
- **Governance** — each connection registers under the label
  `grpc:<service>` ([`GovernLabel`](client.go)); endpoint selection and
  suspension follow the pushed governance rules for that label.
- **gRPC options** — `opts` are passed last to `grpc.NewClient`, so an
  application may override anything the starter sets, including the service
  config.
- **Lazy connect** — like `grpc.NewClient`, `Dial` returns without connecting;
  gRPC connects on the first RPC or an explicit `Connect`.

Examples: [`examples/basic`](examples/basic), [`examples/discovery`](examples/discovery),
[`examples/governance`](examples/governance).
