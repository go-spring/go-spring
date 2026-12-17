# starter-hertz Example

单实例，加上应用自己的中间件链。**starter 不自带任何中间件，包括 recovery**，因为它用 hertz 的 `server.New` 构造引擎，后者不装任何
中间件：中间件由 `Driver` 来加。这里手写了四个，示例因此没有任何额外依赖：recovery、request ID、访问日志挂在
引擎上，CORS 只挂在 `/api` 分组上。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言每个中间件：调用方带来的 request ID 会原样返回、没带时会生成一个；
handler panic 时返回 500 且服务仍在；`/api` 的响应带 CORS 头；预检请求以 204 应答。`check.sh` 要求 `SMOKE OK`
marker，再要求日志里出现被 recovery 接住的那次 panic 的访问日志行，最后确认监听端口已释放。

## 功能

- **Recovery**：handler panic 时应答 `500 {"error":"internal server error"}`，进程不会退出
- **Request ID**：请求带来的 `X-Request-ID` 保留并回显；没带则生成一个，所以每个响应都带 ID
- **访问日志**：每个请求一行 stdout——方法、路径、状态码、耗时——包括被 recovery 接住的 panic 产生的 500
- **CORS**：`/api` 分组带 `Access-Control-Allow-Origin: *`；预检请求以 204 应答，并声明允许 `GET` 与
  `X-Request-ID`

## 中间件顺序

引擎级中间件对每条路由生效；分组级中间件只对该分组生效。链内的先后也有讲究：

```go
h.Use(accessLog(os.Stdout), recovery())          // 引擎：所有路由
api := h.Group("/api", requestID(), cors())      // 分组：仅 /api
```

访问日志刻意放在 recovery **外面**。panic 会沿调用栈回卷，跳过每个中间件在 `c.Next(ctx)` 之后的代码，
所以放在 `recovery` 里面的日志永远写不出 panic 请求的那一行。让 recovery 在日志里面，panic 被转成 500
响应（`c.Abort()` 后 `c.JSON`），链正常返回，日志才记得到这个 500。

这里用到的 hertz 惯用法：中间件是一个 `app.HandlerFunc`——`func(ctx context.Context, c
*app.RequestContext)`——调用 `c.Next(ctx)` 运行链的剩余部分；`c.Abort()` 后接 `c.JSON`（recovery）和
`c.AbortWithStatus`（预检）以一个响应结束链；引擎上的 `h.Use` 和 `h.Group(path, ...)` 分别对应两个
作用域。

引擎自己还有一道兜底：从链里逃出来的 panic 会被接住并交给它的 `PanicHandler`，默认行为是打印堆栈并回一个
空的 500。handler panic 不会让进程退出；中间件补上的是 JSON 错误体和那条日志。

hertz-contrib 组织有现成的 `cors` 和 `requestid` 中间件。这里没有使用，示例因此零额外依赖，
同时展示了那两个包各自做的事。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8051
spring.hertz.api.driver=api
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/middleware
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i -H 'X-Request-ID: req-123' 'http://127.0.0.1:8051/api/greet?name=world'
# -> 200，X-Request-ID: req-123，{"message":"Hi, world"}

curl -i http://127.0.0.1:8051/api/panic
# -> 500，{"error":"internal server error"}

curl -i -X OPTIONS -H 'Origin: http://localhost:3000' \
  -H 'Access-Control-Request-Method: GET' -H 'Access-Control-Request-Headers: X-Request-ID' \
  http://127.0.0.1:8051/api/greet
# -> 204，Access-Control-Allow-Origin: *
```

终端 1 同时会为每个请求打印一行 `access ...`。

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，最后打印
`SMOKE OK`；`check.sh` 要求这个 marker 和访问日志行，然后确认优雅退出后 8051 端口不再接受连接。退出码 0
表示通过。不需要任何外部服务。
