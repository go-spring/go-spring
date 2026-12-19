# starter-goframe/http Basic

[English](README.md) | [中文](README_CN.md)

一个已配置的 goframe HTTP 服务端。starter 拥有 endpoint，应用的 `Server`
bean 拥有路由与响应中间件。

## 展示内容

**1. 一个条目对应一个服务端 bean。** `spring.goframe-http.api` 生成名为
`goframe-http.api` 的 bean，并导出为 `gs.Server`；装配它的是与条目同名的
`Server` bean。

**2. Server 是注入式 bean。** 构造函数接收处理器 bean，因此路由渲染注入的
`Greeter`，而不是包级全局变量：

```go
gs.Provide(func(g *Greeter) StarterGoFrameHTTP.Server { return &apiServer{g} }).Name("api")
```

在 `Build` 里，bean 调用 `NewInstance(config)`，然后把自己的路由和中间件挂到
`Instance.HTTP` 上。

**3. 响应包裹由应用决定。** `ghttp.MiddlewareHandlerResponse` 把规范控制器的
结果包成 `{code,message,data}`。控制器用 `group.Bind` 绑定：goframe 按请求类型上的
`g.Meta` 标签为每个 `(ctx, *Req) (*Res, error)` 方法路由——正是 `gf gen ctrl` 生成的形态。
显式 `WriteStatus` 则保留自己的状态码与响应体。

**4. 停机时排空请求并释放端口。** `check.sh` 还验证 SIGTERM 停机退出码为 0 且
监听器已关闭。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-http.api.addr=127.0.0.1:18080
spring.goframe-http.api.name=goframe-http-basic
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
curl http://127.0.0.1:18080/hello
curl 'http://127.0.0.1:18080/greet?name=Go-Spring'
curl -i http://127.0.0.1:18080/fail
```

## 冒烟测试

```bash
./check.sh
```

示例用真实 HTTP 客户端自断言并打印 `SMOKE OK`；脚本随后检查该标记以及 SIGTERM
优雅停机。退出码 0 即通过，无需外部服务。
