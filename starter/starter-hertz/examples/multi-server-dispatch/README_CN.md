# starter-hertz 示例

两个配置实例由同一个 `RegisterFunc` bean 服务：集中式形态。bean 拿到实例名，在 `Server.Hertz()`
上挂该实例的路由与中间件——`api` 挂示例的路由，`admin` 只挂一个健康路由；监听、超时与 TLS 仍由
starter 拥有。示例不依赖任何外部服务：冒烟客户端直接直连两个地址。

## 验证

`check.sh` 在进程内运行示例：两个 server bean（`api`、`admin`）分别由 `spring.hertz.api` 与
`spring.hertz.admin` 构建，一个 `RegisterFunc` bean 按 `name` 分发，外加直连客户端；断言覆盖两个实例的
路由与中间件作用范围，随后脚本要求 `SMOKE OK` marker，并确认两个监听端口均已释放。

## 功能

- **多实例**：`spring.hertz.api` 在 127.0.0.1:8052，`spring.hertz.admin` 在 127.0.0.1:8053，每个条目一个 `gs.Server` bean，
  以条目名命名
- **一个 `RegisterFunc`、按名派发**：bean 按传入的名字分支——`api` 挂路由与中间件，
  `admin` 只挂一个健康路由
- **单个 `RegisterFunc` bean**：因为它是唯一的一个，两个条目都不需要 `register-func` 键
  （空键表示容器里唯一的那个 bean）
- **路由**：`/echo/:name` 路径参数 + JSON 响应，`/greet` 查询参数 + JSON 响应
- **中间件**：只有 api 实例应用自己的 `X-App` 响应头
- **RegisterFunc 是必需的**：配置了条目却没有 `RegisterFunc` bean 时启动失败，而不是静默不服务

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8052
spring.hertz.admin.addr=127.0.0.1:8053
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/multi-server-dispatch
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://127.0.0.1:8052/echo/hertz
# -> {"message":"Hello, hertz"}

curl 'http://127.0.0.1:8052/greet?name=world'
# -> {"message":"Hi, world"}

curl http://127.0.0.1:8053/health
# -> ok
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，最后
打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8052 与 8053 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。

## 与具名注册示例的对比

兄弟示例 [`examples/multi-server-named-register`](../multi-server-named-register/) 给每个实例一个
具名的 `RegisterFunc` bean，并通过 `register-func` 显式选中。
