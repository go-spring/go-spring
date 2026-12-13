# starter-goframe/grpc 逐实例注册示例

[English](README.md) | [中文](README_CN.md)

本示例展示 goframe gRPC starter 的**逐实例(per-server)**注册形态：两个配置实例(`api` 在
`127.0.0.1:18041`，`admin` 在 `127.0.0.1:18042`)，各自通过条目的 `register-func` 键选择自己
具名的 `RegisterFunc` bean。选择是显式配置而非约定——两个具名 bean 又没有 `register-func`
键时，装配会有歧义并显式报错。

每个 bean 都注册标准 `grpc_health_v1` 服务，且只把自己实例的标签标记为 `SERVING`；其它服务名
在该实例上保持未知。

## RegisterFunc bean

两个 `RegisterFunc` bean，各拥有一个实例的服务：

```go
gs.Provide(func() StarterGoFrameGRPC.RegisterFunc {
	return func(_ string, s *StarterGoFrameGRPC.Server) error {
		registerHealth(s, "api")
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterGoFrameGRPC.RegisterFunc {
	return func(_ string, s *StarterGoFrameGRPC.Server) error {
		registerHealth(s, "admin")
		return nil
	}
}).Name("adminRegister").Caller(1)
```

`registerHealth` 注册 `grpc_health_v1` 并调用 `SetServingStatus(tag, SERVING)`，客户端据此可
证明每个实例跑的是哪个 bean：选错 bean 时被查询的标签会处于未标记状态。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the goframe servers own their ports.
spring.http.server.enabled=false

# Two instances with distinct goframe names, each selecting its own
# RegisterFunc bean by name.
spring.goframe-grpc.api.addr=127.0.0.1:18041
spring.goframe-grpc.api.name=goframe-grpc-ps-api
spring.goframe-grpc.api.register-func=apiRegister

spring.goframe-grpc.admin.addr=127.0.0.1:18042
spring.goframe-grpc.admin.name=goframe-grpc-ps-admin
spring.goframe-grpc.admin.register-func=adminRegister
```

## 运行

```bash
./check.sh
```

`check.sh` 构建并运行示例；自测对两个地址调用 `grpc_health_v1` 的 `Check`，除非各自对自己的
标签返回 `SERVING`，否则以非零码退出。退出码 0 表示通过。

手动验证：

```bash
go run . -manual
# grpc_health_probe -addr=127.0.0.1:18041 -service=api
```

## 与派发示例的对比

兄弟的派发形态只用一个 `RegisterFunc` bean，按传入的 `name` 分支，因此两个条目都不需要
`register-func` 键。本示例则是一个实例一个 bean，并显式选中它。
