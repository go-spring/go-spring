# starter-hertz Example

[English](README.md) | [中文](README_CN.md)

最简单的形态：一个配置实例、一个 `Server` bean、两条路由。监听由 starter 拥有；bean 用 NewInstance 建出引擎并
在上面挂路由。没有第二个实例，没有中间件，没有 TLS。

## 功能

- 一个 server 条目 `spring.hertz.api`，监听 `127.0.0.1:8003`
- 一个与条目同名、名为 `api` 的 `Server` bean；没有自己 bean 的条目构建失败
- bean 在 `Instance.Hertz` 上挂 `/ping`（纯文本）和 `/echo/:name`（JSON）

## 配置

`conf/app.properties`：

```properties
spring.hertz.api.addr=127.0.0.1:8003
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

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `smoke.Run` 请求两条路由，断言全部通过后打印
`SMOKE OK`；`check.sh` 要求退出码为 0，然后确认 8003 端口不再接受连接。退出码 0 表示通过。不需要任何外部服务。

## 接下来看什么

- [`../middleware`](../middleware/)——同样是单实例，加上应用自己的中间件链
- [`../multi-server-shared-routes`](../multi-server-shared-routes/)——两个实例由同一个 server 类型装配，每个条目一个 bean
