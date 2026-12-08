# log/adapters/hclog

[English](README.md) | [中文](README_CN.md)

`log/adapters/hclog` 把通过 HashiCorp [go-hclog](https://github.com/hashicorp/go-hclog)
输出的库 —— Consul、Nomad、Vault SDK —— 接入 Go-Spring 日志管道。它是可选模块：
核心 `go-spring.org/log` 包只依赖标准库。

## 使用方式

```go
var tagHclog = log.RegisterRPCTag("hclog", "")

func main() {
    consulCfg := api.DefaultConfig()
    consulCfg.Logger = hclogadapter.Logger(tagHclog)
    // ...
}
```

## 映射规则

- 级别映射：Trace → TRACE，Debug → DEBUG，Info/NoLevel → INFO，Warn → WARN，
  Error → ERROR；`Off` 直接丢弃。`Level(func(hclog.Level) log.Level)` 可覆盖，
  `DefaultLevel` 已导出，自定义映射可以包裹它。
- 参数（交替 key/value）映射为字段，并遵循 hclog 自身的转换规则：非字符串 key 按 hclog
  的方式字符串化；奇数尾参记为 `EXTRA_VALUE_AT_END`（若是捕获的 stacktrace 则成为
  `stacktrace` 字段）；`hclog.Format` 会被应用；Hex/Octal/Binary/Quote 按 hclog 的方式
  渲染。error 映射为 `log.Err`（键为 `error`）；duration/time 渲染为 `5s` / RFC 3339；
  其余值走 `log.Any`。
- `With` 与 hclog 一致：后写的 key 覆盖先写的，且按 key 排序，因此 `ImpliedArgs` 和输出
  都是确定的。logger 名称记为 `logger`。
- `IsTrace` / `IsDebug` / ... 与 `GetLevel` 都通过同一套 `Level` 映射、从 tag 的配置级别推导。`SetLevel`
  **是 no-op**：过滤由 gs 日志配置决定，库不能绕过配置自行改级别。
- `StandardLogger` / `StandardWriter` 把每个非空行按 INFO 记录，多行会拆成多条记录。
  标准库相关的选项仅为接口兼容而接受，不生效。
- hclog 调用不带 context，因此**不会**注入 trace_id。caller 从调用栈解析：直接调用指向
  库的调用点，StandardLogger 的每一行指向调用 Print/Printf/Println/Output 的代码。

## 安装

```bash
go get go-spring.org/log/adapters/hclog
```

## 许可证

Go-Spring :: Log Adapter :: Hclog 使用 [Apache License 2.0](../../../LICENSE)。
