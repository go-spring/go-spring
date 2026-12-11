# starter-kitex 流式示例

Kitex 为 Thrift 支持的三种流式模式各一个方法：服务端流、客户端流、双向流，走 TTHeaderStreaming
协议。原生流式中间件通过 `server.WithStreamOptions` 与 `client.WithStreamOptions` 安装；Go-Spring
只负责启动和生命周期。不使用注册中心，也不需要 docker，客户端直接连 `host:port`。

[English](README.md) | [中文](README_CN.md)

## 学到什么

- **Thrift 流式在 IDL 里声明，不在 starter 里。** 方法上带 `streaming.mode` 注解，用
  `kitex -streamx` 生成桩代码：

  | 模式 | IDL 注解 | 服务端方法 | 客户端调用 |
  | --- | --- | --- | --- |
  | 服务端流 `Count` | `(streaming.mode="server")` | `Count(ctx, req, stream)`，循环 `stream.Send`，返回即结束 | 打开后循环 `Recv(ctx)` 直到 `io.EOF` |
  | 客户端流 `Sum` | `(streaming.mode="client")` | `Sum(ctx, stream)`，循环 `Recv(ctx)`，读到 `io.EOF` 后 `SendAndClose` | 循环 `Send(ctx, req)`，最后 `CloseAndRecv(ctx)` |
  | 双向流 `Talk` | `(streaming.mode="bidirectional")` | 一个流同时 `Recv(ctx)` 和 `Send(ctx)` | 一个流 `Send(ctx)`、`CloseSend(ctx)`，再 `Recv(ctx)` |

  Thrift 必须加 `-streamx`：默认生成器没有 Thrift 流式形态，会直接丢弃带注解的方法。生成的客户端
  也会自动切到 `transport.TTHeaderStreaming`。

- **判断流结束用 `err == io.EOF`。** 这是 Kitex 文档要求的直接比较；读到 `io.EOF` 的那次不携带消息。

- **流式中间件不是一元中间件。** 一元中间件包的是一次调用；流式中间件在消息经过之前把整个流包一次。
  两个 option 的形状：

  ```go
  server.WithStreamOptions(server.WithStreamMiddleware(serverMW))
  client.WithStreamOptions(client.WithStreamMiddleware(clientMW))
  ```

  本示例在两端统计的是“流”的数量（不是消息数），并断言每打开一个流恰好加一。

- **handler 必须返回，流才会结束。** 客户端看到 `io.EOF` 后，示例统计仍在运行的 handler 数；
  该数必须为 0，这是泄漏检查。

- **装配点在 Driver。** `streamDriver` 是 REPLACE 形态：调用 `Config.ServerOptions`，追加原生流式
  option，构建 `server.NewServer` 并注册生成的服务。starter 与 `app.properties` 里没有任何流式专用
  配置。

- **就绪要看端口，不是 bean 图。** Kitex 在 `Run` 内部绑定监听器，因此自断言先等到
  `127.0.0.1:8891` 可以建立连接再打开流。对尚未监听的 server 打开流可能让客户端卡住。

## 代码结构

- `idl/stream.thrift`：`Numbers` 服务，每种流式模式一个方法
- `scripts/gen-code.sh`：用 `kitex -streamx` 重新生成 `kitex_gen/`
- `kitex_gen/`：生成的桩代码（属于示例，不属于 starter）
- `main.go`：三个 handler、流式中间件、REPLACE Driver 与自断言
- `conf/app.properties`：唯一的 `spring.kitex.numbers` 条目
- `wiring_test.go`、`check.sh`：bean 图校验与冒烟入口

## 手动验证

```bash
cd starter/starter-kitex/example-stream
go run . -manual
```

`Numbers` 监听 `:8891`。用生成的 `numbers` 客户端调用（见 `main.go`）；`Ctrl+C` 退出。

## 冒烟测试

```bash
./check.sh
```

自断言覆盖：

- `Count(5)` 依次收到 `[1 2 3 4 5]`，并以 `io.EOF` 结束
- `Sum(1..10)` 返回 `55`、共 `10` 条消息
- `Talk` 回显 `[one two three]`，`speaker="server"`，以 `io.EOF` 结束
- 服务端与客户端的流式中间件各统计到 3 个流
- 所有流关闭后没有仍在运行的流式 handler

退出码 0 表示通过。不需要任何外部服务。

## 重新生成 Thrift 桩代码

修改 `idl/stream.thrift` 后：

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```

## 值得知道的边界

- **Thrift 流式必须加 `-streamx`。** 不加时生成器会跳过所有带 `streaming.mode` 的方法（默认 Thrift
  流式形态不支持它们）。
- **停机要等退出窗口。** 存在 TTHeaderStreaming 监听器时，Kitex 原生 `Stop` 会等满默认 5 秒退出窗口
  才返回并打印一次 deadline 错误；进程仍然以 0 退出。这是传输层的等待，不是 handler 泄漏：自断言在
  停机前已确认 handler 数为 0。
