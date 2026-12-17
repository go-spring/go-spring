# starter-hertz 示例

两个配置实例由同一个 `Driver` bean 装配：族级选择形态。应用贡献一个 `app` Driver，在
`spring.hertz.default-driver` 里写一次指名它，两个条目都不写 `driver` 键。Driver 不会按传入的实例名
分支（name 是不透明的——`scripts/check-driver-name.sh` 会拒绝），所以两个 server 挂的是同一套路由与
中间件；它们之间的差异在 `Config` 里——这里就是地址。示例不依赖任何外部服务：冒烟客户端直接直连两个
地址。

## 验证

`check.sh` 在进程内运行示例：两个 server bean（`api`、`admin`）分别由 `spring.hertz.api` 与
`spring.hertz.admin` 通过同一个 `app` Driver 构建，外加直连客户端；断言覆盖两个实例的路由以及两个实例上
的中间件，随后脚本要求 `SMOKE OK` marker，并确认两个监听端口均已释放。

## 功能

- **多实例**：`spring.hertz.api` 在 :8052，`spring.hertz.admin` 在 :8053，每个条目一个 `gs.Server` bean，
  以条目名命名
- **一个 `Driver`，写一次选中**：`spring.hertz.default-driver=app` 作用于所有没写 `driver` 的条目——
  正是组织基线表达"我们所有 hertz server 共用一个 driver"的形态
- **每个 server 同一套装配**：Driver 在 `Server.Hertz()` 返回的引擎上挂应用的路由与中间件；两个实例
  只通过 `Config` 不同
- **路由**：`/hertz/:name` 路径参数 + JSON 响应，`/greet` 查询参数 + JSON 响应
- **中间件**：应用自己的 `X-App` 响应头，两个实例上都有

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.hertz.default-driver=app

spring.hertz.api.addr=127.0.0.1:8052
spring.hertz.admin.addr=127.0.0.1:8053
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/multi-server-default-driver
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://localhost:8052/hertz/hertz
# -> {"message":"Hello, hertz"}

curl 'http://localhost:8053/greet?name=world'
# -> {"message":"Hi, world"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，最后
打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8052 与 8053 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。

## 与具名 driver 示例的对比

兄弟示例 [`examples/multi-server-named-driver`](../multi-server-named-driver/) 给每个实例一个自己的
`Driver` bean——路由不同的 server 用这个形态——并通过 `driver` 显式选中。
