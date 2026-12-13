# starter-goframe/ws 逐实例注册示例

[English](README.md) | [中文](README_CN.md)

本示例展示 goframe WebSocket starter 的**逐实例(per-server)**注册形态：两个配置实例(`api`
在 `127.0.0.1:18021`，`admin` 在 `127.0.0.1:18022`)，各自通过条目的 `register-func` 键选择
自己具名的 `RegisterFunc` bean。选择是显式配置而非约定——两个具名 bean 又没有
`register-func` 键时，装配会有歧义并显式报错。

连接建立时，每个 handler 写出自己的实例标签，客户端据此证明是哪个 bean 在服务。goframe 实例
以配置的 `name` 为键，所以下面用了不同的名字。

## RegisterFunc bean

两个 `RegisterFunc` bean，各拥有一个实例的路由：

```go
gs.Provide(func() StarterGoFrameWS.RegisterFunc {
	return func(_ string, s *StarterGoFrameWS.Server) error {
		s.WS().BindHandler("/tag", tagHandler("api"))
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterGoFrameWS.RegisterFunc {
	return func(_ string, s *StarterGoFrameWS.Server) error {
		s.WS().BindHandler("/tag", tagHandler("admin"))
		return nil
	}
}).Name("adminRegister").Caller(1)
```

`tagHandler` 把请求升级为 WebSocket 并发送一次标签，自测据此证明选中的 bean 是正确的。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the goframe servers own their ports.
spring.http.server.enabled=false

# Two instances with distinct goframe names (g.Server keys the instance by
# name), each selecting its own RegisterFunc bean by name.
spring.goframe-ws.api.addr=127.0.0.1:18021
spring.goframe-ws.api.name=goframe-ws-ps-api
spring.goframe-ws.api.register-func=apiRegister

spring.goframe-ws.admin.addr=127.0.0.1:18022
spring.goframe-ws.admin.name=goframe-ws-ps-admin
spring.goframe-ws.admin.register-func=adminRegister
```

## 运行

```bash
./check.sh
```

`check.sh` 构建并运行示例；自测连接两个 `ws://.../tag` 端点，除非各自发送自己的标签，否则以
非零码退出。退出码 0 表示通过。

手动验证：

```bash
go run . -manual
# websocat ws://127.0.0.1:18021/tag ; websocat ws://127.0.0.1:18022/tag
```

## 与派发示例的对比

兄弟的派发形态只用一个 `RegisterFunc` bean，按传入的 `name` 分支，因此两个条目都不需要
`register-func` 键。本示例则是一个实例一个 bean，并显式选中它。
