# starter-kratos/grpc 逐实例注册示例

[English](README.md) | [中文](README_CN.md)

本示例展示 kratos gRPC starter 的**逐实例(per-server)**注册形态：两个配置实例(`api` 在
`127.0.0.1:18051`，`admin` 在 `127.0.0.1:18052`)，各自通过条目的 `register-func` 键选择自己
具名的 `RegisterFunc` bean。选择是显式配置而非约定——两个具名 bean 又没有 `register-func`
键时，装配会有歧义并显式报错。

每个 bean 注册一个手写(不依赖代码生成)的 `ps.Tag` unary 服务，返回自己的实例标签，客户端
据此证明每个实例跑的是哪个 bean。

## RegisterFunc bean

两个 `RegisterFunc` bean，各拥有一个实例的服务：

```go
gs.Provide(func() StarterKratosGRPC.RegisterFunc {
	return func(_ string, s *StarterKratosGRPC.Server) error {
		s.GRPC().RegisterService(&tagDesc, tagImpl{tag: "api"})
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterKratosGRPC.RegisterFunc {
	return func(_ string, s *StarterKratosGRPC.Server) error {
		s.GRPC().RegisterService(&tagDesc, tagImpl{tag: "admin"})
		return nil
	}
}).Name("adminRegister").Caller(1)
```

`tagDesc` 是手写的 `grpc.ServiceDesc`，请求与响应都是 `google.protobuf.StringValue`，因此客户端
可以直接用标准 proto codec 调用它。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos servers own their ports.
spring.http.server.enabled=false

# Two instances with distinct kratos names, each selecting its own RegisterFunc
# bean by name.
spring.kratos-grpc.api.addr=127.0.0.1:18051
spring.kratos-grpc.api.name=kratos-grpc-ps-api
spring.kratos-grpc.api.register-func=apiRegister

spring.kratos-grpc.admin.addr=127.0.0.1:18052
spring.kratos-grpc.admin.name=kratos-grpc-ps-admin
spring.kratos-grpc.admin.register-func=adminRegister
```

## 运行

```bash
./check.sh
```

`check.sh` 构建并运行示例；自测对两个地址调用 `ps.Tag/Get`，除非各自返回自己的标签，否则以
非零码退出。退出码 0 表示通过。

手动验证：

```bash
go run . -manual
# grpcurl -plaintext -d '{}' 127.0.0.1:18051 ps.Tag/Get
```

## 与派发示例的对比

兄弟的派发形态只用一个 `RegisterFunc` bean，按传入的 `name` 分支，因此两个条目都不需要
`register-func` 键。本示例则是一个实例一个 bean，并显式选中它。
