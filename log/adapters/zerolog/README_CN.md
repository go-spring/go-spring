# log/adapters/zerolog

[English](README.md) | [中文](README_CN.md)

`log/adapters/zerolog` 把通过 [github.com/rs/zerolog](https://github.com/rs/zerolog)
输出的库接入 Go-Spring 日志管道。它是可选模块：核心 `go-spring.org/log` 包只依赖标准库。

zerolog 的 hook API 读不到记录的字段，因此本适配器挂在 logger 的输出 writer 上，
读取 zerolog 写出的 JSON 行。

## 使用方式

```go
var tagZerolog = log.RegisterAppTag("zerolog", "")

func main() {
    logger := zerolog.New(zerologadapter.Writer(tagZerolog)).
        With().Timestamp().Caller().Logger()
    logger.Info().Str("k", "v").Msg("hello")
}
```

把适配器作为 logger 的 writer 接入即可；不要把 `zerolog.ConsoleWriter` 串在中间——
适配器读的是 JSON 行，不是控制台文本。

## 映射规则

- 级别字符串：trace/debug/info/warn/error 与 fatal/panic → FATAL；无法识别的字符串按
  INFO 处理。`Level(func(string) log.Level)` 可覆盖，`DefaultLevel` 已导出，
  自定义映射可以包裹它。
- 适配器读取 zerolog 的默认字段名（`level`、`message`、`caller`）。如果库修改了
  zerolog 的包级字段名全局变量，用 `FieldNames(level, message, caller)` 传入相同名字。
- `message` 映射为 gs 消息；`time` 丢弃（由 gs 打时间戳；改名后的时间戳字段会作为普通
  字段保留）；开启 zerolog 的 `Caller()` 时按默认 `file:line` 解析 `caller`
  （自定义 `CallerMarshalFunc` 会整体作为 file、line 为 0）。
- 其余 JSON 字段映射为 gs 字段：字符串、bool、数字、null 保持类型（超过 MaxInt64 的
  整数仍按精确 uint 保留）；对象和数组走 `log.Any`。zerolog 会把 error 编码为字符串，
  因此 `error` 字段以 `log.String` 出现。
- writer 会缓冲未写完的行；不是 JSON 对象的行按 INFO 消息保留，不丢弃。level 对该 tag
  关闭的记录会在 JSON 解码之前直接丢弃。
- 记录不带 context，因此**不会**注入 trace_id。

## 安装

```bash
go get go-spring.org/log/adapters/zerolog
```

## 许可证

Go-Spring :: Log Adapter :: Zerolog 使用 [Apache License 2.0](../../../LICENSE)。
