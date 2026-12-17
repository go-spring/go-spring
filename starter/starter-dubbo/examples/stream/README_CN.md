# starter-dubbo 流式示例

Triple 的三种流式模式各一个 RPC：服务端流、客户端流、双向流。starter 不注册服务；`Driver` 注册生成的
handler，流式方法就是 `protoc-gen-go-triple` 生成的普通 `server.MethodInfo` 条目。

[English](README.md) | [中文](README_CN.md)

## 验证

示例在同一个 server 上跑通三种流式模式并断言各自回显；`check.sh` 确认进程正常结束、端口释放。
生成的 `MethodInfo` 表负责把每个方法路由到对应的流式形态。

## 学到什么

- **流式不需要特殊配置**。`conf/app.properties` 里的服务条目和一元服务完全一样；生成的
  `Numbers_ServiceInfo` 为每个方法声明 `constant.Call*Stream` 类型与 `StreamInitFunc`。
- **三种模式的接口形状不同**（生成在 `idl/proto/stream.triple.go`）：

  | 模式 | 服务端方法 | 客户端调用 |
  | --- | --- | --- |
  | 服务端流 `Count` | `Count(ctx, req, stream)`，循环 `stream.Send`，返回即结束 | 循环 `Recv()` 直到返回 false，再检查 `Err()` |
  | 客户端流 `Sum` | `Sum(ctx, stream)`，循环 `Recv()` 直到返回 false，检查 `Err()` 后返回响应 | 循环 `Send`，最后 `CloseAndRecv()` |
  | 双向流 `Talk` | 一个 stream 同时 `Recv()` 与 `Send()` | 一个 stream：`Send()`、`CloseRequest()`，随后 `Recv()` 直到 `io.EOF` |

- **流结束是 `io.EOF`**。Triple 会把它包一层，所以用 `errors.Is(err, io.EOF)` 判断。客户端流的服务端
  则暴露 bool 组合 `Recv()` / `Err()`：`Recv` 在结束时返回 false，`Err` 报告非 EOF 错误。
- **关闭是显式的**。服务端流 handler 返回即关闭服务端；客户端通过 `Recv()` 返回 false 观察到结束。
  客户端用 `CloseRequest`（双向流）或 `CloseAndRecv`（客户端流）关闭发送侧，handler 的 `Recv` 随即可见 EOF。
- **生成器覆盖三种模式**。`protoc-gen-go-triple` 生成客户端接口、handler 接口与 `MethodInfo` 表；
  `idl/gen-code.sh` 重新生成两个文件。

## 代码结构

- `idl/stream.proto`：服务定义。改完后运行 `./idl/gen-code.sh`
- `idl/proto/stream.pb.go`：消息，由 `protoc-gen-go` 生成
- `idl/proto/stream.triple.go`：客户端/handler 桩与 `MethodInfo`，由 `protoc-gen-go-triple` 生成
- `main.go`：三个方法实现与自断言
- `conf/app.properties`：`spring.dubbo.server.stream` 条目

## 配置

```properties
spring.http.server.enabled=false

spring.dubbo.server.stream.addr=127.0.0.1:20000
spring.dubbo.server.stream.driver=api
spring.dubbo.server.stream.protocol=tri
spring.dubbo.global.config-file=conf/dubbogo.yaml
```

冒烟客户端直接直连 `127.0.0.1:20000`，不依赖注册中心。

## 手动验证

终端 1，启动服务并保持运行：

```bash
cd starter/starter-dubbo/examples/stream
go run . -manual
```

终端 2，用直连 reference 打开服务端流（独立程序自己建 client；应用内代码注入 starter 的
`*client.Client`）：

```go
svc, _ := streampb.NewNumbers(cli, client.WithURL("127.0.0.1:20000"))
count, _ := svc.Count(ctx, &streampb.CountRequest{N: 5})
for count.Recv() {
    fmt.Println(count.Msg().Value)
}
if err := count.Err(); err != nil {
    log.Fatal(err)
}
// -> 1 2 3 4 5，随后服务端关闭流
```

验证完后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
GOWORK=off ./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言三种模式
（服务端流顺序、客户端流求和、双向流回显，以及流正常关闭），最后打印 `SMOKE OK`；`check.sh`
要求这个 marker，然后确认优雅退出后 20000 端口不再接受连接。退出码 0 表示通过。不需要任何外部服务。

在该 module 被加入仓库 `go.work` 之前，需要 `GOWORK=off`。

## 需要知道的边界

- **一个进程只能有一个真正服务的 server。** 与其他示例相同的 dubbo-go 限制：服务注册是进程级的，
  本示例只服务一个 server 条目。
- **流式不改变生命周期。** dubbo-go 的 `Serve` 仍然阻塞，排水归它的信号处理器；关闭契约见 starter README。
