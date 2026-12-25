# starter-gin Example

[English](README.md) | [中文](README_CN.md)

最简单的形态：一个配置实例、一个 `Server` bean、两条路由。监听由 starter 拥有；bean 在它拿到的引擎上挂
路由。没有别的——没有第二个实例，没有中间件，没有 TLS。

## 验证

`check.sh` 在进程内运行示例：一个由 `spring.gin.api` 构建的 server bean（`api`），以及把 `/ping` 和
`/echo/:name` 挂到 `Instance.Engine` 上的 `Server` bean。断言覆盖这两条路由；脚本随后要求 `SMOKE OK`
marker，并确认监听端口已释放。

## 功能

- **单实例**：`spring.gin.api` 在 :8020，一个以条目命名的 `gs.Server` bean
- **`Server`**：bean 在 `Instance.Engine` 上挂一条纯文本路由和一条带 JSON 响应的路径参数路由
- **bean 与条目同名**：`spring.gin.api` 由名为 `api` 的 `Server` bean 装配；条目没有自己的 bean 就构造失败

## 配置

`conf/app.properties`：

```properties
spring.gin.api.addr=127.0.0.1:8020
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-gin/examples/basic
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://127.0.0.1:8020/ping
# -> pong

curl http://127.0.0.1:8020/echo/gin
# -> {"message":"Hello, gin"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `smoke.Main` 自断言两条路由，最后打印
`SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8020 端口不再接受连接。退出码 0 表示通过。
不需要任何外部服务。

## 接下来看什么

- [`../middleware`](../middleware/)——同样是单实例，加上应用自己的中间件链
- [`../multi-server-shared-routes`](../multi-server-shared-routes/)——两个实例用同一个 server 类型装配，每个条目一个 bean
