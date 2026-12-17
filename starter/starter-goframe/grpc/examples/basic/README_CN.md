# starter-goframe/gRPC Basic

[English](README.md) | [中文](README_CN.md)

两个行为不同的 gRPC 条目，各自由具名的 `Driver` bean（`driver.go`）装配。driver 不会按实例名分支，所以差异就是两个 bean，逐条目选中。

## 展示内容

**1. 条目是独立服务端。** `spring.goframe-grpc.api` 与
`spring.goframe-grpc.admin` 成为两个端口上的两个 `gs.Server` bean。

**2. 一个条目一个 Driver。** `admin` Driver 给自己实例的回显加前缀，客户端能分辨是哪个条目回答的；`api` Driver 不加。

**3. 业务状态原样透传。** 保留消息 `fail` 返回 `codes.InvalidArgument`，消息内容
保持不变。

**4. 停机释放两个监听器。** 示例断言容器停止后两个端口都已关闭。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-grpc.api.addr=127.0.0.1:18001
spring.goframe-grpc.api.driver=api
spring.goframe-grpc.api.name=goframe-grpc-api
spring.goframe-grpc.admin.addr=127.0.0.1:18011
spring.goframe-grpc.admin.driver=admin
spring.goframe-grpc.admin.name=goframe-grpc-admin
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
grpcurl -plaintext -d '{"message":"hello"}' 127.0.0.1:18001 echo.EchoService/Echo
grpcurl -plaintext -d '{"message":"hello"}' 127.0.0.1:18011 echo.EchoService/Echo
grpcurl -plaintext -d '{"message":"fail"}' 127.0.0.1:18001 echo.EchoService/Echo
```

## 冒烟测试

```bash
./check.sh
```

示例用真实 gRPC 调用自断言两个条目与业务错误，打印 `SMOKE OK`；脚本检查该标记
以及两个端口上的 SIGTERM 优雅停机。无需外部服务。
