# starter-go-zero/rest WebSocket 示例

[English](README.md) | [中文](README_CN.md)

一个 go-zero REST server，在原生 `rest.Server` 上承载一条 **WebSocket** 路由，由应用的
`Driver` bean 挂载。WebSocket 是 go-zero 在 `rest.Server` 之上提供的唯一非请求/响应形态，
而 go-zero 的 `.api` DSL 无法描述它，所以这里全部手写：帧类型放在 `main.go`，升级循环就是
路由的 handler。示例用真实 WebSocket 客户端自断言，失败以非零退出。

## 讲了什么

**1. WebSocket 路由是一条 handler 永不返回的路由。** 它升级连接并在连接的整个生命周期内
持有它，每收一帧答一帧；升级之后 `httpx.Parse` / `httpx.OkJsonCtx` 都不再参与：

```go
srv.REST().AddRoutes([]rest.Route{
	{Method: http.MethodGet, Path: "/greet", Handler: d.greetWS},
})
```

**2. 升级能成立，是因为 go-zero 的 response writer 支持 `http.Hijacker`**，所以 WS 路由
和 REST 路由一样挂法——没有单独的 server，也没有单独的端口。

**3. 单帧错误不会拆掉连接。** 畸形帧得到 `{"error":"bad json"}` 的应答，循环继续；只有读
或写失败（或客户端 Close）才结束它。

**4. 原生配置保持原生。** `conf/api.yaml` 是由 `conf.Load` 加载的 go-zero 配置；
`spring.go-zero-rest.addr` 负责端点。按请求的 `Timeout` 对已升级的连接不生效。

## 配置

`conf/app.properties`：

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.driver=api
spring.go-zero-rest.config-file=conf/api.yaml
```

## 手动验证

```bash
cd starter/starter-go-zero/rest/examples/websocket
go run . -manual
```

然后把任意 WebSocket 客户端指向 `ws://127.0.0.1:8888/greet`，发送
`{"name":"go-zero"}`；server 在同一连接上应答 `{"greeting":"Hello, go-zero!"}`，每帧一次。
`wscat -c ws://127.0.0.1:8888/greet` 即可。

## 冒烟测试

```bash
./check.sh
```

示例拨通进程内的 server，在同一连接上先发一帧畸形帧、再发两帧正常帧，逐帧断言应答，
打印 `SMOKE OK`；`check.sh` 随后验证 SIGTERM 停机退出码为 0 且端口已释放。不需要任何
外部服务。
