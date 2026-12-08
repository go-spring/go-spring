# log/adapters/logr

[English](README.md) | [中文](README_CN.md)

`log/adapters/logr` 把通过 [go-logr](https://github.com/go-logr/logr) 输出的库
—— client-go、OpenTelemetry SDK、controller-runtime —— 接入 Go-Spring 日志管道。
它是可选模块：核心 `go-spring.org/log` 包只依赖标准库。

## 使用方式

```go
var tagLogr = log.RegisterRPCTag("logr", "")

func main() {
    otel.SetLogger(logradapter.Logger(tagLogr))
    klog.SetLogger(logradapter.Logger(tagLogr))
}
```

## 映射规则

- verbosity 映射：`V(0)` → INFO，`V(1)` → DEBUG，更高 → TRACE；
  `Level(func(int) log.Level)` 可覆盖，`DefaultLevel` 已导出，自定义映射可以包裹它。
- `WithValues` / `WithName` 映射为字段（名称放在 `logger` 字段）；caller 指向库的
  调用点，使用 `WithCallDepth` 的包装也能正确归属。归属由 gs log 包解析，因此其
  caller 配置（`fast` / `none`）同样生效。
- 实现 `logr.Marshaler` 的值会调用 `MarshalLog`；`error`、duration、time 分别渲染为
  `log.Err` / `5s` / RFC 3339 字段，其余值走 `log.Any`。
- logr 调用不带 context，因此**不会**注入 trace_id；需要上下文关联的库请走 slog。

## 安装

```bash
go get go-spring.org/log/adapters/logr
```

## 许可证

Go-Spring :: Log Adapter :: Logr 使用 [Apache License 2.0](../../../LICENSE)。
