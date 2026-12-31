# starter-echo Example

[English](README.md) | [中文](README_CN.md)

最简单的形态：一个配置实例、一个 `Server` bean、两条路由。starter 拥有监听器；bean 用 NewInstance 建出引擎并在上面挂路由。没有别的——没有第二个实例，除一个响应头外没有中间件，没有 TLS。

## 验证

`check.sh` 在进程内运行示例：一个 server bean（`api`）由 `spring.echo.api` 构建，`Server` bean 在 `Instance.Echo` 上挂 `/echo/:name` 与 `/greet`。断言覆盖两条路由；脚本随后要求退出码为 0，并确认监听端口已释放。

## 功能

- **单实例**：`spring.echo.api` 在 `127.0.0.1:8002`，一个 `gs.Server` bean 以条目名命名
- **`Server`**：bean 在 `Instance.Echo` 上挂一条路径参数路由与一条查询参数路由（JSON 响应），以及应用自己的 `X-App` 头
- **与条目同名的 bean**：`spring.echo.api` 由名为 `api` 的 `Server` bean 服务；没有自己 bean 的条目构造失败
- **路由**：`/echo/:name` 路径参数 + JSON 响应，`/greet` 查询参数 + JSON 响应
- **中间件**：应用自己的 `X-App` 响应头

## 配置

`conf/app.properties`：

```properties
# 唯一的实例，路由由应用 Server bean（main.go）挂载。
spring.echo.api.addr=127.0.0.1:8002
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

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `smoke.Run` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求退出码为 0，然后确认优雅退出后 8002 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
