# starter-grpc/client

[English](README.md) | [中文](README_CN.md)

`starter-grpc` 的出向（client）半边：按 §2.2 的配置驱动 client starter。每个
`spring.grpc-client.<name>` 条目变成一个名为 `<name>` 的 `*Client` bean，类型内嵌
`*grpc.ClientConn`，生成的 stub 直接接收它。

## 配置

```properties
# 发现路由：service-name 经 discovery 后端解析，并由本 module 的 resolver + picker 做负载均衡
spring.grpc-client.echo.service-name=echo
spring.grpc-client.echo.discovery=default

# 或固定地址直连（mesh 模式也走这条）
# spring.grpc-client.echo.addr=127.0.0.1:9090
```

```go
import StarterGRPCClient "go-spring.org/starter-grpc/client"

type Service struct {
    Conn *StarterGRPCClient.Client `autowire:"echo"`
}
```

- **寻址** — `service-name` 与 `discovery` 走进程内发现与负载均衡（scheme
  `gsdiscovery://<discovery>/<service-name>`）；`addr` 为固定地址直连。地址必填：
  两者至少一个，`service-name` 优先，mesh 模式下改拨 `addr`（见
  `discovery.Addressing`）。
- **负载均衡链与治理** — 发现路由的条目在构造期把负载均衡链注册到
  `loadbalance.Manager` 的 `grpc:<service-name>` 标签下（固定地址条目按
  `grpc:<addr>` 标签治理），`Close` 时释放；同一服务标签的第二个条目在构造期报错。
- **治理与观测** — 每个一元 RPC 经条目自己的 executor 执行（声明的操作是
  `rpc.client`，`rpc.system=grpc`、`rpc.method=<完整方法名>`），超时/重试、熔断和限流
  由治理规则热更新；`Unavailable` 可重试。流式 RPC 不经过该拦截器。
- **TLS** — 共享 `tls` 块（`tls.enabled`、`tls.ca-file`、`tls.cert-file` /
  `tls.key-file`、`tls.server-name`）；关闭时使用 gRPC 明文凭据。
- **Driver** — 每条目经 `driver` 键（缺省取 `spring.grpc-client.default-driver`）
  选择 `Driver` bean；内置 `DefaultDriver` 无条件注册。
- **延迟连接** — 与 `grpc.NewClient` 一样，构造返回时不建立连接；首次 RPC 或
  `Connect` 时连接。`Close` 是 bean 的 destroy 钩子，关闭连接并释放链与 executor。

示例：[`examples/basic`](examples/basic)、[`examples/discovery`](examples/discovery)、
[`examples/governance`](examples/governance)。
