# starter-gin 示例

[English](README.md) | [中文](README_CN.md)

**逐实例（per-server）**形态：两个路由不同的配置实例，各自由与自己同名的 `Server` bean 装配。
一个 bean 只服务于与它同名的条目，因此任何实例都不会误用另一个实例的路由。路由不同的 server 用这个形态：server 不会按传入的实例名分支。示例不依赖任何外部服务：冒烟客户端直接直连两个地址。

## 验证

`check.sh` 在进程内运行示例：两个 server bean（`api`、`admin`）、两个具名 `Server` bean，
以及直连客户端；断言证明每个实例运行的是自己的 bean，随后脚本要求 `SMOKE OK` marker，并确认两个
监听端口均已释放。

## 功能

- **多实例**：`spring.gin.api` 在 `127.0.0.1:18001`，`spring.gin.admin` 在 `127.0.0.1:18002`，
  每个条目一个 `gs.Server` bean，以条目名命名
- **具名 `Server` bean**：`api` 与 `admin`，各拥有一个实例的路由
- **没有选择键**：条目只由与自己同名的 bean 装配，没有别的可能
- **逐实例证明**：每个 server 用 `/whoami` 返回自己的实例标签，自测据此证明每个实例是由正确的 bean 构建的

## Server bean

```go
gs.Provide(func() StarterGin.Server { return apiServer{} }).Name("api")
gs.Provide(func() StarterGin.Server { return adminServer{} }).Name("admin")
```

## 配置

`conf/app.properties`：

```properties
# Disable Go-Spring's built-in HTTP server so the gin servers own their ports.

# Two instances, each with a Server bean named after it (main.go).
spring.gin.api.addr=127.0.0.1:18001
spring.gin.admin.addr=127.0.0.1:18002
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-gin/examples/multi-server-different-routes
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://127.0.0.1:18001/whoami
# -> api

curl http://127.0.0.1:18002/whoami
# -> admin
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `smoke.Main` 自断言——请求
`http://127.0.0.1:18001/whoami` 与 `http://127.0.0.1:18002/whoami`，除非它们分别返回 `api` 和
`admin`，否则失败——最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 18001 与
18002 端口不再接受连接。退出码 0 表示通过。不需要任何外部服务。

## 与共享路由示例的对比

兄弟示例 [`examples/multi-server-shared-routes`](../multi-server-shared-routes/) 把同一个 server 类型
注册到两个名字下——装配相同的 server 用这个形态。本示例给每个实例一个自己的 server 类型。
