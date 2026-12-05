# starter-grpc

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

`starter-grpc-server` 基于 [google.golang.org/grpc](https://pkg.go.dev/google.golang.org/grpc)
为 Go-Spring 服务提供轻量的 gRPC 服务器封装：只需注册服务，Starter 会自动完成监听、
生命周期和优雅停机。

## 安装

```bash
go get go-spring.org/starter-grpc
```

## 快速开始

### 1. 引入 `starter-grpc-server` 包

参见 [main.go](example/main.go) 文件。

```go
import "go-spring.org/starter-grpc-server"
```

### 2. 配置 gRPC 服务器

在项目的[配置文件](example/conf/app.properties)中添加 gRPC 配置：

```properties
spring.http.server.enabled=false
spring.grpc.server.addr=:9494

# 消息大小上限与并发限制（0 表示使用 gRPC 默认值）。
spring.grpc.server.max-recv-msg-size=4194304
spring.grpc.server.max-send-msg-size=4194304
spring.grpc.server.max-concurrent-streams=100
spring.grpc.server.connection-timeout=0

# 服务端 keepalive 策略（0 表示保持 gRPC 默认值）。
spring.grpc.server.keepalive.time=2h
spring.grpc.server.keepalive.timeout=20s
spring.grpc.server.keepalive.max-connection-idle=0
spring.grpc.server.keepalive.max-connection-age=0

# 标准 grpc_health_v1 健康检查服务（默认开启）。
spring.grpc.server.health.enabled=true

# 传输层 TLS：启用并指定 PEM 证书/私钥路径。
spring.grpc.server.tls.enabled=false
spring.grpc.server.tls.cert-file=
spring.grpc.server.tls.key-file=
```

### 3. 注册 gRPC 服务

参见 [main.go](example/main.go) 文件。

```go
gs.Provide(&Controller{})
gs.Provide(func(c *Controller) StarterGRPCServer.ServiceRegister {
    return func(svr *grpc.Server) {
        proto.RegisterEchoServiceServer(svr, c)
    }
})
```

## 核心功能

**panic 恢复** —— 始终安装在最内层的 `Recover` 拦截器：handler panic 被转换为
`codes.Internal` 并经共享 panic 链上报（由 `go-spring.org/log` 落结构化日志），
而不是崩掉整个进程 —— grpc-go 自身对 handler panic 不做任何恢复。放在最内层，
转换后的错误会回穿 tracing/metrics/resilience，被完整观测到。

[示例](example/main.go) 展示了 3 个 gRPC 关键能力，均在 `runTest` 中做了端到端断言：

1. **一元 Echo 调用**：客户端调用 `EchoService.Echo` 并拿到原样返回的消息，验证标准的
   请求/响应链路。
2. **服务端一元拦截器（中间件）**：`LoggingInterceptor` 是一个真实的
   `grpc.UnaryServerInterceptor`，会打印被调用的方法名并读取入向 metadata 中的
   `x-app`。此处演示按服务组合拦截器；starter 另提供
   应用拦截器也可以 bean 形式提供——注入 server 构造器集合，装到内置链最外层
   （内部经 `grpc.ChainUnaryInterceptor` 组装）。客户端使用
   `metadata.NewOutgoingContext` 发送 `x-app=go-spring`，调用仍然成功，证明拦截器
   已运行且未影响业务返回。
3. **通过 `grpc.SetHeader` 回写响应头**：handler 在响应头中写入
   `x-handler=echo`；客户端通过 `grpc.Header(&md)` 调用选项捕获并断言。

## 可观测

* **访问日志** —— 每次调用一行，始终安装：`observer.tracing.enabled` /
  `observer.metrics.enabled` 两个开关都管不到它（RPC 家族要求每个成员都必须有）。
  tag 为 `_app_grpc_access`（`log.RegisterAppTag("grpc", "access")`）；字段为
  `rpc.system`（`grpc`）、`rpc.method`、`status`（`ok`|`error`）、
  `rpc.grpc.status_code`、`duration_ms`，失败时另有 `error`。
* **Trace 与指标** —— 默认开启，走 `starter-otel` 安装的全局 OTel；未引入时是静默
  no-op。span 以完整方法名命名；时长/计数指标带 `rpc.system`、`rpc.method`、`status`
  与 `rpc.grpc.status_code`。instrument 清单见
  [USAGE §4.2](USAGE_CN.md#42-指标名与属性metricsgo-meter-go-springorgstarter-grpc)。

## 说明

- Starter 监听地址由 `${spring.grpc.server.addr}` 决定——无默认值；设置该 key 即注册 server bean（不存在 `enabled` key）。
- 只需要注册一个 `ServiceRegister` Bean 即可激活整个服务器。
