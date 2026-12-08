# log/adapters/logr

[English](README.md) | [中文](README_CN.md)

`log/adapters/logr` routes libraries that log through
[go-logr](https://github.com/go-logr/logr) — client-go, the OpenTelemetry SDK,
controller-runtime — into the Go-Spring log pipeline. It is an optional module:
the core `go-spring.org/log` package depends only on the standard library.

## Usage

```go
var tagLogr = log.RegisterRPCTag("logr", "")

func main() {
    otel.SetLogger(logradapter.Logger(tagLogr))
    klog.SetLogger(logradapter.Logger(tagLogr))
}
```

## Mapping

- Verbosity maps as `V(0)` → INFO, `V(1)` → DEBUG, higher → TRACE.
  `Level(func(int) log.Level)` overrides the mapping; `DefaultLevel` is
  exported so a custom mapping can wrap it.
- `WithValues` / `WithName` become fields (`logger` carries the name); the
  caller is attributed to the library's call site, including wrappers that use
  `WithCallDepth`. Attribution goes through the gs log package, so its caller
  type (`fast` / `none`) applies.
- `logr.Marshaler` values are marshalled; `error` values, durations and times
  are rendered as `log.Err` / `5s` / RFC 3339 fields; every other value goes
  through `log.Any`.
- logr calls carry no context, so context fields (trace_id) are **not**
  injected. Libraries that need correlation should log through slog instead.

## Installation

```bash
go get go-spring.org/log/adapters/logr
```

## License

Go-Spring :: Log Adapter :: Logr is licensed under the
[Apache License 2.0](../../../LICENSE).
