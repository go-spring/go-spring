# starter-kitex 示例

在 `spring.kitex` 下配置一个 Kitex server。starter 不注册服务、不装中间件：应用提供一个
名为 `kitex` 的 `Server` bean（注册服务，并安装原生 server middleware 和 TTHeader meta handler）。
不使用注册中心，也不需要 docker，客户端直接连 `host:port`。

## 功能

- **一个 server**：监听 `:8888`，服务名 `echo-api`
- **注入 `Server`**：`Greeter` 是 Go-Spring bean，被注入到 `Server` 构造函数
  以及它注册的 handler 中，所以配置的问候词会出现在响应里
- **原生 option**：`Build` 把 `server.WithMiddleware(countingServerMW)` 与 TTHeader meta handler 交给
  `NewInstance`，由它追加在配置生成的 option 之后
- **bean 名为 `kitex`**：每进程一个 server，进程里必须有且只有一个叫这个名字的 `Server` bean；
  没有的话进程校验失败
- **server middleware**：`countingServerMW` 通过原生 `server.WithMiddleware` 安装，围绕每次
  handler 调用执行
- **client middleware**：`countingClientMW` 通过原生 `client.WithMiddleware` 安装，围绕客户端的
  每次调用执行
- **业务错误**：`fail` 请求返回 `kerrors.NewBizStatusError(12001, ...)`；客户端用
  `kerrors.FromBizStatusError` 读回。Kitex 通过 TTHeader 传输错误码，因此两端都安装了
  `transmeta` handler
- **优雅停机**：示例通过 `smoke.Main` 退出，`check.sh` 随后断言 listener 已释放
- **Thrift 桩代码**：`idl/echo.thrift` 由 `scripts/gen-code.sh` 编译到 `kitex_gen/`；
  生成物属于示例，不属于 starter

## 配置

`conf/app.properties`：

```properties
spring.kitex.addr=:8888
spring.kitex.name=echo-api
spring.kitex.compatible-unary-middleware=true
```

打开 `compatible-unary-middleware` 是因为 starter 自行构建原生 server，没有走会自动加上它的
生成版 `NewServer`。

## 手动验证

终端 1，启动服务并保持运行：

```bash
cd starter/starter-kitex/examples/basic
go run . -manual
```

服务监听 `:8888`。用生成的 Kitex 客户端代码调用：普通请求返回 `Hello, <message>`，
`fail` 返回业务码 `12001`。验证完成后 `Ctrl+C` 退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例；示例自断言 server、两个中间件与业务错误，打印 `SMOKE OK`，失败时非零退出；脚本随后断言端口已释放。
不需要任何外部服务。

## 重新生成 Thrift 桩代码

修改 `idl/echo.thrift` 后：

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```
