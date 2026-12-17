# starter-goframe/gRPC Streaming

[English](README.md) | [中文](README_CN.md)

goframe 不包装流：流式服务与一元服务一样注册到 `Server.GRPC()`，grpcx 原生的
流 tracing 会包裹每条流。

## 展示内容

**1. 所有 RPC 形态共用一个注册器。**
`stream.RegisterNumbersServer(s.GRPC(), ...)` 注册服务端流 `Count` 与双向流
`Talk`。

**2. 服务端流以 EOF 结束。** `Count(5)` 发送 1..5 后返回；客户端的 `Recv` 循环以
`io.EOF` 结束。

**3. 双向流是交错的。** `Talk` 收到一行就回显一行，客户端关闭发送侧后结束流。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-grpc.numbers.addr=127.0.0.1:18121
spring.goframe-grpc.numbers.driver=api
spring.goframe-grpc.numbers.name=goframe-grpc-stream
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：用 `grpcurl` 调用 `stream.Numbers/Count` 与 `stream.Numbers/Talk`，
或直接运行 `./check.sh` 使用脚本化客户端。

## 冒烟测试

```bash
./check.sh
```

示例用真实 gRPC 客户端驱动两种流模式，打印 `SMOKE OK`；脚本检查该标记以及
SIGTERM 优雅停机。无需外部服务。
