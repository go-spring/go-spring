# starter-go-zero/rest 示例

[English](README.md) | [中文](README_CN.md)

同一个 go-zero REST server 的两个实例，都通过各自 `driver` 键点名的 `Driver` bean 装配。
starter 不挂任何东西，路由归 Driver。应用会对两个实例做自断言，失败以非零码退出。

## 它讲了什么

**1. Driver 是注入的 bean。** 它的构造函数接收 handler bean，路由渲染注入的 `Greeter`，而不是包级全局：

```go
gs.Provide(func() *Greeter { return &Greeter{prefix: "Hi"} })
gs.Provide(func(g *Greeter) StarterGoZeroREST.Driver {
	return apiDriver{greeter: g}
}).Name("apiDriver")
```

**2. 两个实例，一个 Driver。** 每个条目是独立键集、独立端口、独立 server bean。`driver` 键选择
bean；`name` 覆盖默认的 `go-zero`；`addr` 是唯一必填键：

```properties
spring.go-zero-rest.api.driver=apiDriver
spring.go-zero-rest.api.addr=0.0.0.0:8888
spring.go-zero-rest.api.name=greet

spring.go-zero-rest.admin.driver=apiDriver
spring.go-zero-rest.admin.addr=0.0.0.0:8889
spring.go-zero-rest.admin.name=greet-admin
```

**3. 用 go-zero 自己的响应助手。** `httpx.OkJson` 写成功体；`httpx.ErrorCtx` 走
`httpx.SetErrorHandler` 安装的进程级错误渲染器，把类型化业务错误变成自己的状态码和 JSON 体：

```go
httpx.SetErrorHandler(func(err error) (int, any) {
	var be *bizError
	if errors.As(err, &be) {
		return be.code, map[string]any{"code": be.code, "message": be.message}
	}
	return http.StatusInternalServerError, map[string]string{"message": err.Error()}
})
```

**4. 优雅停机。** `check.sh` 以 manual 模式再跑一次二进制，发 `SIGTERM`，要求进程以 0 退出且
监听器已关闭。Go-Spring 的 `Stop` 执行 go-zero 的进程级 shutdown 阶段，所以进程内每个 go-zero
server 都关闭监听器并排空。

## 路由

| 实例 | 地址 | 路由 | 结果 |
| --- | --- | --- | --- |
| `api` | `127.0.0.1:8888` | `GET /greet?name=world` | `{"message":"Hi, world"}` |
| `api` | `127.0.0.1:8888` | `GET /fail` | HTTP 418，`{"code":418,"message":"greeting refused"}` |
| `admin` | `127.0.0.1:8889` | `GET /greet?name=admin` | `{"message":"Hi, admin"}` |

## 手动测试

终端 1，启动两个实例并保持运行：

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
curl 'http://127.0.0.1:8889/greet?name=admin'
# -> {"message":"Hi, admin"}
```

验证完毕后按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例（应用自断言两个实例），然后再以 manual 模式跑一次，断言 `SIGTERM`
是优雅停机。退出码 0 表示通过；不需要任何外部服务。
