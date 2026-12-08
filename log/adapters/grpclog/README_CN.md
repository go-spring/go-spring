# log/adapters/grpclog

[English](README.md) | [中文](README_CN.md)

`log/adapters/grpclog` 把 gRPC 的内部日志（`grpclog`：resolver、transport、
balancer 事件）接入 Go-Spring 日志管道。它是可选模块：核心 `go-spring.org/log`
包只依赖标准库。

## 使用方式

```go
var tagGrpc = log.RegisterRPCTag("grpc", "")

func main() {
    grpclogadapter.Install(tagGrpc) // 等价于 grpclog.SetLoggerV2(grpclogadapter.New(tagGrpc))
    // ...
}
```

grpclog 是全局 logger 且无锁保护：必须在任何 gRPC 代码运行之前安装。
`GRPC_GO_LOG_SEVERITY_LEVEL` 与 `GRPC_GO_LOG_VERBOSITY_LEVEL` 只配置 gRPC 默认 logger；
安装本适配器后它们不再生效。

## 映射规则

- Info/Warning/Error 映射为 INFO/WARN/ERROR；`ln` 与 `f` 变体级别相同，分别按
  `fmt.Sprintln` / `fmt.Sprintf` 语义处理（尾部换行会被去掉）。
- gRPC 的 `V(l)` 是单一阈值（`l <= verbosity`）。适配器从 tag 推导该阈值：
  TRACE → 无限大，DEBUG → 1，其余 → 0（gRPC 默认）。这样 `V(0)` 与严重级别无关、
  恒为开启，`V` 对任意 level range 都单调，且 tag 未调到 TRACE 时 `V(2)` 保持关闭。
  `Verbosity(func(*log.Tag) int)` 可覆盖推导逻辑，`DefaultVerbosity` 已导出，
  自定义推导可以包裹它。被 `V` 放行的日志仍按方法自身的级别（通常是 INFO）记录——
  开闸不会改变记录的级别。
- Fatal 以 FATAL 记录后 `os.Exit(1)`，与 gRPC 的契约一致。若该 tag 配置的是异步 logger，
  进程可能在 FATAL 记录落盘前退出——请为该 tag 使用同步 logger。FATAL 记录与其他记录
  一样受 tag 级别范围过滤：范围排除 FATAL 时记录被丢弃，但进程依然退出。
- grpclog 调用不带 context，因此**不会**注入 trace_id。caller 从调用栈解析，
  file/line 指向 gRPC 内部的调用点（直接调用 logger 方法时指向业务代码）。
  经 grpclog 包级函数（`grpclog.Infof` 等）调用时会归属到那个转发函数；
  gRPC 自身都走 component logger，所以这只影响外部调用方。
- 适配器同时实现了 `grpclog.DepthLoggerV2`。gRPC 内部大量通过 component logger
  （`grpclog.Component`）走 Depth 方法打日志；实现它们后 caller 仍指向真实调用点，
  而不是 grpclog 内部的转发函数，component 名称也保留在消息里。

## 安装

```bash
go get go-spring.org/log/adapters/grpclog
```

## 许可证

Go-Spring :: Log Adapter :: Grpclog 使用 [Apache License 2.0](../../../LICENSE)。
