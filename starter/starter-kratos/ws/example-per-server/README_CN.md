# starter-kratos/ws 逐实例注册示例

[English](README.md) | [中文](README_CN.md)

本示例展示 kratos-transport WebSocket starter 的**逐实例(per-server)**注册形态：两个配置实例
(`api` 在 `127.0.0.1:18071`，`admin` 在 `127.0.0.1:18072`)，各自通过条目的 `register-func`
键选择自己具名的 `RegisterFunc` bean。选择是显式配置而非约定——两个具名 bean 又没有
`register-func` 键时，装配会有歧义并显式报错。

每个 bean 把应用自定义的标签帧类型绑定到一个 handler，在同一个会话上回以自己的实例标签，
客户端据此证明每个实例跑的是哪个 bean。

## RegisterFunc bean

两个 `RegisterFunc` bean，各拥有一个实例的 handler：

```go
gs.Provide(func() StarterKratosWS.RegisterFunc {
	return func(_ string, s *StarterKratosWS.Server) error {
		registerTag(s.WS(), "api")
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterKratosWS.RegisterFunc {
	return func(_ string, s *StarterKratosWS.Server) error {
		registerTag(s.WS(), "admin")
		return nil
	}
}).Name("adminRegister").Caller(1)
```

`registerTag` 绑定 `tagMessageType`(应用自定义的帧判别符，值为 `1`)，handler 回发
`map[string]string{"message": tag}`。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos servers own their ports.
spring.http.server.enabled=false

# Two instances with distinct kratos names, each selecting its own RegisterFunc
# bean by name.
spring.kratos-ws.api.addr=127.0.0.1:18071
spring.kratos-ws.api.name=kratos-ws-ps-api
spring.kratos-ws.api.path=/api
spring.kratos-ws.api.register-func=apiRegister

spring.kratos-ws.admin.addr=127.0.0.1:18072
spring.kratos-ws.admin.name=kratos-ws-ps-admin
spring.kratos-ws.admin.path=/admin
spring.kratos-ws.admin.register-func=adminRegister
```

## 运行

```bash
./check.sh
```

`check.sh` 构建并运行示例；自测连接 `/api` 与 `/admin`，发送一个标签帧消息，除非各自回以自己
的标签，否则以非零码退出。退出码 0 表示通过。

手动验证：

```bash
go run . -manual
# websocat ws://127.0.0.1:18071/   # send a framed tag message
```

## 与派发示例的对比

兄弟的派发形态只用一个 `RegisterFunc` bean，按传入的 `name` 分支，因此两个条目都不需要
`register-func` 键。本示例则是一个实例一个 bean，并显式选中它。
