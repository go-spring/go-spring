# starter-hertz 示例

[English](README.md) | [中文](README_CN.md)

**逐实例（per-server）**注册形态：两个配置实例，各自通过条目的 `register-func` 键选择自己具名的
`RegisterFunc` bean。没有单个分发函数，也没有容器级默认值——选择是显式配置，因此任何实例都不会
误用另一个实例的路由。示例不依赖任何外部服务：冒烟客户端直接直连两个地址。

## 验证

`check.sh` 在进程内运行示例：两个 server bean（`api`、`admin`）、两个具名 `RegisterFunc` bean，
以及直连客户端；断言证明每个实例运行的是自己的 bean，随后脚本要求 `SMOKE OK` marker，并确认两个
监听端口均已释放。

## 功能

- **多实例**：`spring.hertz.api` 在 `127.0.0.1:18005`，`spring.hertz.admin` 在 `127.0.0.1:18006`，
  每个条目一个 `gs.Server` bean，以条目名命名
- **具名 `RegisterFunc` bean**：`apiRegister` 与 `adminRegister`，各拥有一个实例的路由
- **显式选择**：每个条目通过 `spring.hertz.<name>.register-func` 指名自己的 bean；两个具名 bean 又
  没有 `register-func` 键时，装配会有歧义并显式报错
- **逐实例证明**：每个 bean 用 `/whoami` 返回自己的实例标签，自测据此证明选中的 bean 是正确的

## RegisterFunc bean

```go
gs.Provide(func() StarterHertz.RegisterFunc {
	return func(_ string, s *StarterHertz.Server) error {
		s.Hertz().GET("/whoami", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "api") })
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterHertz.RegisterFunc {
	return func(_ string, s *StarterHertz.Server) error {
		s.Hertz().GET("/whoami", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "admin") })
		return nil
	}
}).Name("adminRegister").Caller(1)
```

## 配置

`conf/app.properties`：

```properties
# Disable Go-Spring's built-in HTTP server so the hertz servers own their ports.
spring.http.server.enabled=false

# Two instances, each naming its own RegisterFunc bean. Selection is explicit
# config: with two named beans and no register-func key, wiring would be
# ambiguous and fail loud.
spring.hertz.api.addr=127.0.0.1:18005
spring.hertz.api.register-func=apiRegister

spring.hertz.admin.addr=127.0.0.1:18006
spring.hertz.admin.register-func=adminRegister
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/multi-server-named-register
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://127.0.0.1:18005/whoami
# -> api

curl http://127.0.0.1:18006/whoami
# -> admin
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言——请求
`http://127.0.0.1:18005/whoami` 与 `http://127.0.0.1:18006/whoami`，除非它们分别返回 `api` 和
`admin`，否则失败——最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 18005 与
18006 端口不再接受连接。退出码 0 表示通过。不需要任何外部服务。

## 与派发示例的对比

兄弟示例 [`examples/multi-server-dispatch`](../multi-server-dispatch/) 只用一个 `RegisterFunc`
bean，按传入的 `name` 派发，因此两个条目都不需要 `register-func` 键。本示例则是一个实例一个
bean，并显式选中它。
