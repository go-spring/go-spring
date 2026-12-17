# starter-hertz Example

最简单的形态：一个配置实例、一个 `Driver` bean、两条路由。监听由 starter 拥有；bean 在它拿到的引擎上挂
路由。没有别的——没有第二个实例，没有中间件，没有 TLS。

## 验证

`check.sh` 在进程内运行示例：一个由 `spring.hertz.api` 构建的 server bean（`api`），以及把 `/ping` 和
`/echo/:name` 挂到 `Server.Engine()` 上的 `Driver` bean。断言覆盖这两条路由；脚本随后要求 `SMOKE OK`
marker，并确认监听端口已释放。

## 功能

- **单实例**：`spring.hertz.api` 在 :8003，一个以条目命名的 `gs.Server` bean
- **`Driver`**：bean 在 `Server.Engine()` 上挂一条纯文本路由和一条带 JSON 响应的路径参数路由
- **`driver=api`**：条目指名自己的 bean；starter 内建的 `DefaultDriver` 与它并存，空键会是歧义

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=:8003
spring.hertz.api.driver=api
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/basic
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://127.0.0.1:8003/ping
# -> pong

curl http://127.0.0.1:8003/echo/hertz
# -> {"message":"Hello, hertz"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言两条路由，最后打印
`SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8003 端口不再接受连接。退出码 0 表示通过。
不需要任何外部服务。

## 接下来看什么

- [`../middleware`](../middleware/)——同样是单实例，加上应用自己的中间件链
- [`../multi-server-default-driver`](../multi-server-default-driver/)——两个实例由同一个 `Driver` 装配，族级写一次选中
