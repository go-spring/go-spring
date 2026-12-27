# log/adapters/logrus

[English](README.md) | [中文](README_CN.md)

`log/adapters/logrus` 把通过
[github.com/sirupsen/logrus](https://github.com/sirupsen/logrus) 输出的库接入
Go-Spring 日志管道。它实现 `logrus.Hook`。它是可选模块：核心 `go-spring.org/log`
包只依赖标准库。

## 使用方式

```go
var tagLogrus = log.RegisterAppTag("logrus", "")

func main() {
    logger := logrus.New()
    logger.AddHook(logrusadapter.Hook(tagLogrus))
    logger.Info("hello")
}
```

## 映射规则

- 级别映射：Trace → TRACE，Debug → DEBUG，Info → INFO，Warn → WARN，
  Error → ERROR，Panic → PANIC，Fatal → FATAL；`Level(func(logrus.Level) log.Level)`
  可覆盖，`DefaultLevel` 已导出，自定义映射可以包裹它。
- `Entry.Data` 映射为字段（key 排序，输出稳定）；duration 与 time 渲染为 `5s` /
  RFC 3339，`error` 值映射为 `log.Err`。其余值走 `log.Any`。
- 仅当 logger 开启 `ReportCaller` 时记录 caller。
- 记录的 context 取自 `Entry.Context`，其中注入的上下文字段（trace_id）会保留；
  没有 context 的 entry 回退到 `context.Background()`，不注入任何字段。

## 注意：Hook 是附加的

`Hook` 是 logrus 的 hook，hook 执行后 logrus 仍会把记录写到自己的 `Out`。如果只想
输出到 gs，除 `AddHook` 外还要调用 `logger.SetOutput(io.Discard)`。

## 注意：两级过滤

logrus 在 hook 运行**之前**就按自己的 logger 级别丢弃记录。如果希望只由 gs 决定保留哪些
日志，把 logrus logger 的级别设为 `TraceLevel`，级别配置放在 gs 的 tag 上。

## 安装

```bash
go get go-spring.org/log/adapters/logrus
```

## 许可证

Go-Spring :: Log Adapter :: Logrus 使用 [Apache License 2.0](../../../LICENSE)。
