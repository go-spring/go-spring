# starter-echo Example

[English](README.md) | [中文](README_CN.md)

一个实例，`Driver` 挂上应用自己写的中间件链：恢复、请求 ID、访问日志、CORS。starter 不内建任何
中间件——包括恢复——所以每个横切行为都是应用的职责，这个示例展示的在 Echo 上这份职责长什么样。

## 验证

`check.sh` 在进程内运行示例：一个由 `spring.echo.api` 构建的 server、一个挂中间件链和两条路由的
`Driver` bean，以及走一遍这些路由的客户端。断言覆盖生成的请求 ID 与回显的请求 ID、panic 的
处理器返回 500 JSON 且进程之后仍在服务、CORS 预检由策略应答、访问日志；最后确认监听端口已释放。

## 功能

- **恢复**：Echo 不会 recover panic 的处理器（`net/http` 按连接 recover 并关掉连接），所以应用自己的
  `recovery` 中间件把 panic 转成 error，经 `HTTPErrorHandler` 应答为 `500 {"error":"Internal Server Error"}`
- **请求 ID**：`requestID` 回显调用方带的 `X-Request-ID`，没带时生成一个随机的 128 位 ID；响应头总会带上
- **访问日志**：`accessLog` 每个请求写一行——方法、路径、状态、耗时——并包在恢复之外，所以以 panic 结束的
  请求也会带着最终状态被记下来
- **CORS**：group 级中间件应答 `/api` 上的 `OPTIONS` 预检，返回 `204`、`Access-Control-Allow-Origin: *`，
  并允许 `X-Request-ID`
- **顺序有意义**：`e.Use(requestID, accessLog, recovery)`——先分配 ID 日志才能指名请求，日志包住恢复

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.echo.api.addr=127.0.0.1:8022
spring.echo.api.driver=api
```

没有中间件配置键：中间件链是代码，由 `Driver` bean 挂载。

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-echo/examples/middleware
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i 'http://127.0.0.1:8022/api/greet?name=world'
# -> X-Request-ID: <生成的>，{"message":"Hi, world","request_id":"<同一个 id>"}

curl -i -H 'X-Request-ID: req-7' http://127.0.0.1:8022/api/greet
# -> X-Request-ID: req-7

curl -i http://127.0.0.1:8022/api/panic
# -> 500 {"error":"Internal Server Error"}

curl -i -X OPTIONS -H 'Origin: https://example.com' \
  -H 'Access-Control-Request-Method: GET' http://127.0.0.1:8022/api/greet
# -> 204，Access-Control-Allow-Origin: *
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8022 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
