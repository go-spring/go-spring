# starter-go-zero/rest 示例

[English](README.md) | [中文](README_CN.md)

一个 go-zero REST server，由应用的 `RegisterFunc` 挂载。starter 不挂任何东西，所以
RegisterFunc 拥有路由。应用用真实 HTTP 客户端自断言，失败时非零退出。

## 演示什么

**1. RegisterFunc 是注入式 bean。** 它的构造函数接收 handler bean，因此路由渲染的是注入的
`Greeter`，而不是包级全局：

```go
gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} })
gs.Provide(func(g *Greeter) StarterGoZeroREST.RegisterFunc {
	return func(s *rest.Server) error {
		routes(s, g)
		return nil
	}
})
```

**2. 一个 server，两个键。** `addr` 是唯一必填键；`name` 覆盖 `go-zero` 默认值：

```properties
spring.go-zero-rest.addr=0.0.0.0:8888
spring.go-zero-rest.name=greet
```

**3. go-zero 自己的响应助手。** `httpx.OkJson` 写成功体。`httpx.ErrorCtx` 触发
`httpx.SetErrorHandler` 安装的进程级错误渲染器，把带类型的业务错误变成自己的 status 和 JSON：

```go
httpx.SetErrorHandler(func(err error) (int, any) {
	var be *bizError
	if errors.As(err, &be) {
		return be.code, map[string]any{"code": be.code, "message": be.message}
	}
	return http.StatusInternalServerError, map[string]string{"message": err.Error()}
})
```

**4. 优雅停机。** `check.sh` 以 manual 模式启动二进制，发送 `SIGTERM`，要求进程退出 0 且监听器
关闭。Go-Spring 的 `Stop` 执行 go-zero 的进程级 shutdown 阶段，进程内每个 go-zero server 都会
关闭监听器并排空。

## 路由

| 地址 | 路由 | 结果 |
| --- | --- | --- |
| `127.0.0.1:8888` | `GET /greet?name=world` | `{"message":"Hi, world"}` |
| `127.0.0.1:8888` | `GET /fail` | HTTP 418，`{"code":418,"message":"greeting refused"}` |

## 手工验证

终端 1：

```bash
cd starter/starter-go-zero/rest/example-basic
go run . -manual
```

终端 2：

```bash
curl 'http://127.0.0.1:8888/greet?name=world'
# -> {"message":"Hi, world"}
curl -i 'http://127.0.0.1:8888/fail'
# -> HTTP/1.1 418 ... {"code":418,"message":"greeting refused"}
```

按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例（应用自断言 server），再以 manual 模式重复进程，断言 `SIGTERM` 优雅
停机。退出码 0 表示通过；不需要外部服务。
