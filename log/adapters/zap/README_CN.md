# log/adapters/zap

[English](README.md) | [中文](README_CN.md)

`log/adapters/zap` 把通过 [go.uber.org/zap](https://github.com/uber-go/zap)
输出的库接入 Go-Spring 日志管道。它实现 `zapcore.Core`，zap logger 的输出直接进入
gs 管道，而不再写自己的 sink。它是可选模块：核心 `go-spring.org/log` 包只依赖标准库。

## 使用方式

```go
var tagZap = log.RegisterAppTag("zap", "")

func main() {
    logger := zap.New(zapadapter.Core(tagZap), zap.AddCaller())
    logger.Info("hello", zap.String("k", "v"))
}
```

要让 caller 正确归属，必须加 `zap.AddCaller()`；否则记录的 file/line 为空。

## 映射规则

- 级别映射：Debug → DEBUG，Info → INFO，Warn → WARN，Error 与 DPanic → ERROR，
  Panic 与 Fatal → FATAL；`Level(func(zapcore.Level) log.Level)` 可覆盖，
  `DefaultLevel` 已导出，自定义映射可以包裹它。
- 类型化字段保留类型：bool / int / uint / float 按原类型进入 gs；duration 与 time
  渲染为 `5s` / RFC 3339；`zap.Error` 在 `error` 键上映射为 `log.Err`。
  Object / array / inline marshaler 与 `Stringer` 交给 zap 自己的编码器渲染，
  内容不会丢。Namespace 用 `.` 扁平化（`http.method`）；其余值走 `log.Any`。
- `logger.With(...)` 的字段一并转发；`zap.Skip` 字段丢弃。
- zap logger 名称记为 `logger`；`zap.AddStacktrace` 捕获的堆栈记为 `stacktrace`。
- zap 记录不带 context，因此**不会**注入 trace_id。
- `Sync` 是 no-op：刷新由 gs 管道自己负责。

## 安装

```bash
go get go-spring.org/log/adapters/zap
```

## 许可证

Go-Spring :: Log Adapter :: Zap 使用 [Apache License 2.0](../../../LICENSE)。
