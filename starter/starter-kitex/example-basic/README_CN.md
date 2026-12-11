# starter-kitex 示例

在 `spring.kitex.api` 与 `spring.kitex.backup` 下配置两个 Kitex 实例，各自由 `driver` 键指定的 `Driver` bean 装配。
starter 不注册服务、不装中间件：这些都归 driver，本示例展示了两种定制形态。不使用注册中心，也不需要 docker，
客户端直接连 `host:port`。

## 功能

- **两个实例**：`api` 监听 `:8888`、服务名 `echo-api`；`backup` 监听 `:8889`、服务名 `echo-backup`；
  每个条目选择自己的 Driver bean
- **注入 Driver bean**：`Greeter` 是 Go-Spring bean，被注入到两个 Driver 构造函数以及它们注册的 handler 中，
  所以配置的问候词会出现在响应里
- **REPLACE 形态**（`api`）：`replaceDriver` 从 `Config.ServerOptions` 出发，追加 `server.WithMiddleware`
  和 TTHeader meta handler，自行构建原生 server 并注册服务
- **ADD 形态**（`backup`）：`backupDriver` 嵌入 `DefaultDriver`，再在 `Server.Kitex()` 上注册服务
- **server middleware**：`countingServerMW` 通过原生 `server.WithMiddleware` 安装，围绕每次 handler 调用执行
- **client middleware**：`countingClientMW` 通过原生 `client.WithMiddleware` 安装，围绕 `api` 客户端的每次调用执行
- **业务错误**：`fail` 请求返回 `kerrors.NewBizStatusError(12001, ...)`；客户端用 `kerrors.FromBizStatusError`
  读回。Kitex 通过 TTHeader 传输错误码，因此两端都安装了 `transmeta` handler
- **优雅停机**：在临时端口上另起一个 server，通过 `StarterKitex.Server.Stop` 停止，示例断言该端口不再接受连接
- **Thrift 桩代码**：`idl/echo.thrift` 由 `scripts/gen-code.sh` 编译到 `kitex_gen/`；生成物属于示例，不属于 starter

## 配置

`conf/app.properties` 里的两个条目：

```properties
spring.kitex.api.driver=kitexReplaceDriver
spring.kitex.api.addr=:8888
spring.kitex.api.name=echo-api
spring.kitex.backup.driver=kitexBackupDriver
spring.kitex.backup.addr=:8889
spring.kitex.backup.name=echo-backup
```

两个实例都打开了 `compatible-unary-middleware`，因为 driver 自行构建原生 server，没有走会自动加上它的
生成版 `NewServer`。

## 手动验证

终端 1，启动服务并保持运行：

```bash
cd starter/starter-kitex/example-basic
go run . -manual
```

`api` 监听 `:8888`，`backup` 监听 `:8889`。用生成的 Kitex 客户端代码调用：普通请求返回 `Hello, <message>`，
`fail` 返回业务码 `12001`。验证完成后 `Ctrl+C` 退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例；示例自断言两个实例、两个中间件、业务错误与优雅停机，失败时非零退出。
不需要任何外部服务。

## 重新生成 Thrift 桩代码

修改 `idl/echo.thrift` 后：

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```
