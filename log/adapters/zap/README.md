# log/adapters/zap

[English](README.md) | [中文](README_CN.md)

`log/adapters/zap` routes libraries that log through
[go.uber.org/zap](https://github.com/uber-go/zap) into the Go-Spring log
pipeline. It implements `zapcore.Core`, so a zap logger writes into gs instead
of its own sinks. It is an optional module: the core `go-spring.org/log`
package depends only on the standard library.

## Usage

```go
var tagZap = log.RegisterAppTag("zap", "")

func main() {
    logger := zap.New(zapadapter.Core(tagZap), zap.AddCaller())
    logger.Info("hello", zap.String("k", "v"))
}
```

`zap.AddCaller()` is required for caller attribution; without it the recorded
file/line are empty.

## Mapping

- Levels map as Debug → DEBUG, Info → INFO, Warn → WARN, Error and DPanic →
  ERROR, Panic and Fatal → FATAL. `Level(func(zapcore.Level) log.Level)`
  overrides the mapping; `DefaultLevel` is exported so a custom mapping can
  wrap it.
- Typed fields keep their type: bool / int / uint / float reach gs as such;
  duration and time render as `5s` / RFC 3339; `zap.Error` becomes `log.Err`
  under the `error` key. Object / array / inline marshalers and `Stringer`
  values are rendered by zap's own encoder, so their content is kept.
  Namespaces flatten with `.` (`http.method`); other values go through
  `log.Any`.
- `logger.With(...)` fields are forwarded; `zap.Skip` fields are dropped.
- The zap logger name is recorded as `logger`; a stack captured with
  `zap.AddStacktrace` is recorded as `stacktrace`.
- zap records carry no context, so context fields (trace_id) are **not**
  injected.
- `Sync` is a no-op: the gs pipeline owns its own flushing.

## Installation

```bash
go get go-spring.org/log/adapters/zap
```

## License

Go-Spring :: Log Adapter :: Zap is licensed under the
[Apache License 2.0](../../../LICENSE).
