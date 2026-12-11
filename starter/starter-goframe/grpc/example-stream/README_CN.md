# starter-goframe/grpc 流式示例

一个 gRPC 服务，包含一个服务端流式 RPC 和一个双向流式 RPC。goframe 没有额外的流式抽象：
服务注册到 `Server.GRPC()` 的方式和一元服务完全相同，grpcx 默认的流式 tracing 链会自动包住每个流。

[English](README.md) | [中文](README_CN.md)

## 学到什么

- **流式不需要特殊配置。** 生成的 `RegisterNumbersServer` 挂在和一元服务相同的
  `grpc.ServiceRegistrar` 上；`grpcx.Server.New` 已经装了 `ChainStream(StreamTracing)`，
  无需额外设置就有了流级链路追踪。
- **两种模式的接口形状不同**（由 `protoc-gen-go-grpc` 生成，见 `idl/stream/`）：

  | 模式 | 服务端方法 | 客户端调用 |
  | --- | --- | --- |
  | 服务端流 `Count` | `Count(req, stream)`，循环 `stream.Send`，返回即结束流 | 循环 `Recv()` 直到 `io.EOF` |
  | 双向流 `Talk` | 一个 stream 同时 `Recv` 和 `Send` | 一个 stream 同时 `Send` 和 `Recv`，`CloseSend` 后读到 `io.EOF` |

- **流结束的标志是 `err == io.EOF`。** 客户端收到它就退出接收循环，其他错误都是真实失败。
  服务端方法返回，就是服务端流正常关闭。
- **服务注册仍归 Driver。** `streamDriver` 用追加式形态：调用
  `DefaultDriver.CreateServer`，再在 `Server.GRPC()` 上注册服务。条目的
  `spring.goframe-grpc.numbers.driver` 键点名这个 bean。
- **停机后监听器随之消失。** `gs.RunSmoke` 返回后，示例会拨号该端口，连接未被拒绝则失败。

## 代码结构

- `idl/stream.proto`：服务定义。改完后运行 `./idl/gen-code.sh` 重新生成桩代码
- `idl/stream/`：生成的消息与 gRPC 桩代码
- `main.go`：追加式 Driver、两个方法实现和自断言
- `conf/app.properties`：一个 `spring.goframe-grpc.numbers` 条目

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-goframe/grpc/example-stream
go run . -manual
```

终端 2，用 grpcurl 驱动两种模式：
```bash
# 服务端流：每行一个 Number
grpcurl -plaintext -d '{"n":5}' localhost:8121 stream.Numbers/Count
# -> {"value":1} ... {"value":5}

# 双向流：stdin 每行一个 JSON 对象
printf '{"text":"one","speaker":"client"}\n{"text":"two","speaker":"client"}\n' \
  | grpcurl -plaintext -d @ localhost:8121 stream.Numbers/Talk
# -> {"text":"one","speaker":"server"} ...
```

按 Ctrl+C 停止，示例随后检查监听端口已关闭。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自测完成，退出码 0 表示通过。自断言覆盖：`Count(5)` 按序收到
`[1 2 3 4 5]`，`Talk` 回显 `[one two three]` 且 speaker 为 server。不需要任何外部服务。
