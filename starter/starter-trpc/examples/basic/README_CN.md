# starter-trpc 示例

tRPC 侧全部配置在 `trpc_go.yaml` 里，和 tRPC-Go 文档写法一致；Go-Spring 只提供生命周期和 bean。

## 功能

- **原生框架配置**：`trpc_go.yaml` 定义监听、filter、客户端后端、admin 和一个插件，starter 按
  `trpc.NewServer` 的顺序启动它
- **客户端零 option**：`greet.NewGreetServiceClientProxy()` 不传参数，地址和超时来自文件的 `client.service`
- **生态 filter**：`recovery`（import `trpc-filter/recovery`，在 `filter` 里点名）把 handler 的 panic 变成错误码 31，
  server 继续服务
- **超时**：文件给后端 200ms，`slow` 请求在客户端超时，返回 `TRPC_CLIENT_INVOKE_TIMEOUT_ERR`
- **业务错误码**：`refuse` 用 `errs.New(12001, ...)` 返回，这是业务失败传达给框架的方式；调用方用 `errs.Code` 读回
- **异步处理**：`async` 立即回包，真正的工作交给 `trpc.Go`——它会克隆请求 ctx（handler 返回后请求 ctx 就被取消），
  并给 goroutine 限定生命周期；通过 admin 命令可以看到工作何时完成
- **自定义插件 + filter**：`greeting.go` 按生态的形状写插件，读 `plugins.greeting.default.word`，
  注册 server filter 把问候词交给 handler
- **链路透传**：client 带 `x-from` 调用，handler 用 `trpc.SetMetaData` 回写 `x-echo`
- **admin**：文件打开 11014 端口，示例断言 `/is_healthy/`、`/cmds` 和自定义命令 `/cmds/greet/hits`
- **注册**：应用提供一个名为 `trpc` 的 `StarterTRPC.Server` bean，构造时注入 `Counter` bean；它像对 `trpc.NewServer()`
  的返回值那样把服务注册到 server 上，并加上 admin 命令
- **同进程第二个服务**：`EchoService` 在 `trpc_go.yaml` 里有独立条目和端口，同一个 `Server` bean 注册两个服务
- **客户端一元 filter**：`clientfilter.go` 按名字注册 filter，Greet 后端在 `client.filter` 里引用；filter 添加的
  请求 metadata 会被 handler 回显
- **压缩**：Echo 后端配置 `compression: 1`（gzip），4KB 报文可以完整往返
- **单次调用选项覆盖文件**：一次调用传 `client.WithTimeout(50ms)`，覆盖文件里的 200ms

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-trpc/examples/basic
go run . -manual
```

终端 2：
```bash
# admin
curl http://127.0.0.1:11014/cmds
curl http://127.0.0.1:11014/is_healthy/
curl http://127.0.0.1:11014/cmds/greet/hits

# 改 filter 行为不用重编译：把日志级别调成 debug
curl http://127.0.0.1:11014/cmds/loglevel?logger=default -XPUT -d value="debug"
```

用任意 tRPC 客户端调用 `127.0.0.1:8000` 上的 `trpc.helloworld.greet.GreetService/Greet`，
响应为 `{"greeting":"Welcome,<name>!"}`（`Welcome` 来自 `trpc_go.yaml` 的 `plugins.greeting.default.word`）。

验证完成后 `Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。不需要任何外部服务。
