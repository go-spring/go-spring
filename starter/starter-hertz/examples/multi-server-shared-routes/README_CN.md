# starter-hertz 示例

[English](README.md) | [中文](README_CN.md)

共享路由形态：两个配置实例，路由与中间件完全相同。每个条目仍然要有自己的 `Server` bean——bean 必须与
条目同名——但两个 bean 都是同一个 `appServer` 类型，装配只写一遍。Server 不会按传入的实例名分支
（name 是不透明的——`scripts/check-driver-name.sh` 会拒绝），所以两个 server 挂的是同一套路由与
中间件；它们之间的差异在 `Config` 里——这里就是地址。示例不依赖任何外部服务：冒烟客户端直接直连两个
地址。

## 验证

`check.sh` 在进程内运行示例：两个 server bean（`api`、`admin`）分别由 `spring.hertz.api` 与
`spring.hertz.admin` 通过同一个 `appServer` 类型构建，外加直连客户端；断言覆盖两个实例的路由以及两个实例上
的中间件，随后脚本要求 `SMOKE OK` marker，并确认两个监听端口均已释放。

## 功能

- **多实例**：`spring.hertz.api` 在 :8052，`spring.hertz.admin` 在 :8053，每个条目一个 `gs.Server` bean，
  以条目名命名
- **一个 server 类型、两个 bean**：`api` 与 `admin` 都是 `appServer{}`；bean 必须与条目同名，所以共享
  装配就是同一个类型按条目各注册一次
- **每个 server 同一套装配**：`Server` bean 在 `Instance.Hertz` 持有的引擎上挂应用的路由与中间件；两个实例
  只通过 `Config` 不同
- **路由**：`/echo/:name` 路径参数 + JSON 响应，`/greet` 查询参数 + JSON 响应
- **中间件**：应用自己的 `X-App` 响应头，两个实例上都有

## 配置

`conf/app.properties`：

```properties
spring.hertz.api.addr=127.0.0.1:8052
spring.hertz.admin.addr=127.0.0.1:8053
```

```go
gs.Provide(func() StarterHertz.Server { return appServer{} }).Name("api")
gs.Provide(func() StarterHertz.Server { return appServer{} }).Name("admin")
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/multi-server-shared-routes
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://localhost:8052/echo/hertz
# -> {"message":"Hello, hertz"}

curl 'http://localhost:8053/greet?name=world'
# -> {"message":"Hi, world"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `smoke.Main` 自断言上面每个功能，最后
打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8052 与 8053 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。

## 与不同路由示例的对比

兄弟示例 [`examples/multi-server-different-routes`](../multi-server-different-routes/) 给每个实例一个自己的
server 类型——路由不同的 server 用这个形态。
