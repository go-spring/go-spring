# starter-echo Example

一个配置实例，路由与中间件由单个 `Driver` bean 挂载。这个 bean 拿到实例名，在
`Server.Echo()` 上挂载全部内容；监听、超时与 TLS 由 starter 拥有。条目用 `driver` 指名它：starter 内建的 `DefaultDriver` 与它并存，
空键会是歧义。

## 验证

`check.sh` 在进程内运行示例：一个由 `spring.echo.api` 构建的 server，以及把示例的路由与中间件
挂在 `Server.Echo()` 上的 `Driver` bean；断言覆盖路径参数路由、查询参数路由与应用自己的
中间件，并确认优雅关闭后监听端口已释放。

## 功能

- **实例**：`spring.echo.api` 在 :8002
- **`Driver`**：bean 在 `Server.Echo()` 上挂路由与应用自己的中间件
- **路由**：`/echo/:name` 路径参数 + JSON 响应，`/greet` 查询参数 + JSON 响应
- **中间件**：应用自己的 `X-App` 响应头

## 配置

`conf/app.properties`：

```properties
# 关闭 Go-Spring 内置 HTTP server，端口由 echo server 占用。
spring.http.server.enabled=false

# 唯一的实例，路由由应用 Driver bean（driver.go）挂载。
spring.echo.api.addr=:8002
spring.echo.api.driver=api
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-echo/examples/basic
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://localhost:8002/echo/echo
# -> {"message":"Hello, echo"}

curl 'http://localhost:8002/greet?name=world'
# -> {"message":"Hi, world"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8002 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
