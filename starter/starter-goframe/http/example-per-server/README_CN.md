# starter-goframe/http 逐实例注册示例

[English](README.md) | [中文](README_CN.md)

本示例展示 goframe HTTP starter 的**逐实例(per-server)**注册形态：两个配置实例(`api` 在
`127.0.0.1:18011`，`admin` 在 `127.0.0.1:18012`)，各自通过条目的 `register-func` 键选择自己
具名的 `RegisterFunc` bean。选择是显式配置而非约定——两个具名 bean 又没有 `register-func`
键时，装配会有歧义并显式报错，因此实例之间不会误用对方的路由。

## RegisterFunc bean

两个 `RegisterFunc` bean，各拥有一个实例的路由：

```go
gs.Provide(func() StarterGoFrameHTTP.RegisterFunc {
	return func(_ string, s *StarterGoFrameHTTP.Server) error {
		s.HTTP().BindHandler("/whoami", func(r *ghttp.Request) { r.Response.Write("api") })
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterGoFrameHTTP.RegisterFunc {
	return func(_ string, s *StarterGoFrameHTTP.Server) error {
		s.HTTP().BindHandler("/whoami", func(r *ghttp.Request) { r.Response.Write("admin") })
		return nil
	}
}).Name("adminRegister").Caller(1)
```

每个 bean 用 `/whoami` 返回自己的实例标签，自测据此证明选中的 bean 是正确的。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the goframe servers own their ports.
spring.http.server.enabled=false

# Two instances, each naming its own RegisterFunc bean. With two named beans
# and no register-func key, wiring would be ambiguous and fail loud.
spring.goframe-http.api.addr=127.0.0.1:18011
spring.goframe-http.api.name=goframe-http-ps-api
spring.goframe-http.api.register-func=apiRegister

spring.goframe-http.admin.addr=127.0.0.1:18012
spring.goframe-http.admin.name=goframe-http-ps-admin
spring.goframe-http.admin.register-func=adminRegister
```

## 运行

```bash
./check.sh
```

`check.sh` 构建并运行示例；自测请求 `http://127.0.0.1:18011/whoami` 与
`http://127.0.0.1:18012/whoami`，除非它们分别返回 `api` 和 `admin`，否则以非零码退出。
退出码 0 表示通过。

手动验证：

```bash
go run . -manual
# curl http://127.0.0.1:18011/whoami ; curl http://127.0.0.1:18012/whoami
```

## 与派发示例的对比

兄弟示例 `example-basic` 只用一个 `RegisterFunc` bean，按传入的 `name` 派发，因此两个条目
都不需要 `register-func` 键。本示例则是一个实例一个 bean，并显式选中它。
