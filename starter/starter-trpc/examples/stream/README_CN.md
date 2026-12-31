# starter-trpc 流式示例

tRPC 的三种流式模式各一个 RPC，外加统计消息数的流式 filter。tRPC 侧全部配置在 `trpc_go.yaml` 里，
Go-Spring 只负责启动和生命周期。

[English](README.md) | [中文](README_CN.md)

## 学到什么

- **流式不需要特殊配置**。`trpc_go.yaml` 里的 `Numbers` 就是一个普通 service 条目，生成代码里的
  `StreamHandle` 会让框架按流式分发。
- **三种模式的接口形状不同**（由 `trpc create` 生成，见 `idl/proto/stream.trpc.go`）：

  | 模式 | 服务端方法 | 客户端调用 |
  | --- | --- | --- |
  | 服务端流 `Count` | `Count(req, stream)`，循环 `stream.Send`，返回即结束 | 收到 stream 后循环 `Recv()` 直到 `io.EOF` |
  | 客户端流 `Sum` | `Sum(stream)`，循环 `Recv()`，读到 `io.EOF` 后 `SendAndClose` 回一个响应 | 循环 `Send`，最后 `CloseAndRecv()` |
  | 双向流 `Talk` | 一个 stream 同时 `Recv` 和 `Send` | 一个 stream 同时 `Send` 和 `Recv`，`CloseSend` 后读到 `io.EOF` |

- **判断流结束必须用 `err == io.EOF`**，不能用 `errors.Is`：底层连接断开时框架包了一层 `io.EOF`，
  `errors.Is` 会把异常断开误判成正常结束。这是官方文档明确要求的。
- **客户端流的结束信号**：客户端 `CloseSend` / `CloseAndRecv`，服务端的 `Recv()` 返回 `io.EOF`。
- **流式 filter 和一元 filter 不是一回事**。一元 filter 包的是一次调用；流式 filter 包的是 stream 本身，
  通过重写 `RecvMsg` / `SendMsg` 观察每一条消息。服务端用 `server.RegisterStreamFilter`，
  客户端用 `client.RegisterStreamFilter`，在 `trpc_go.yaml` 里用 `stream_filter` 点名。
- **数消息要数成功的那次读**。读到 `io.EOF` 的那次 `RecvMsg` 也算一次调用但不带消息，
  所以 `streamfilter.go` 只在 `err == nil` 时计数。

## 代码结构

- `idl/stream.proto`：服务定义。改完后运行 `./idl/gen.sh` 重新生成桩代码
- `main.go`：服务实现（三个方法）和自断言
- `streamfilter.go`：两端的流式 filter 和计数器
- `trpc_go.yaml`：服务条目和客户端后端，各点名了 `stream_filter`

## 手动验证

```bash
cd starter/starter-trpc/examples/stream
go run . -manual
```

然后用任意 tRPC 客户端调用 `127.0.0.1:8001` 上的 `trpc.helloworld.stream.Numbers`。
验证完成后 `Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

自断言覆盖三种流式模式的结果，以及流式 filter 在两端统计到的消息数（服务端收 14 发 9，客户端反之）。
不需要任何外部服务，退出码 0 表示通过。
