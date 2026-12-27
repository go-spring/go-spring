# log/adapters/logrus

[English](README.md) | [中文](README_CN.md)

`log/adapters/logrus` routes libraries that log through
[github.com/sirupsen/logrus](https://github.com/sirupsen/logrus) into the
Go-Spring log pipeline. It implements `logrus.Hook`. It is an optional module:
the core `go-spring.org/log` package depends only on the standard library.

## Usage

```go
var tagLogrus = log.RegisterAppTag("logrus", "")

func main() {
    logger := logrus.New()
    logger.AddHook(logrusadapter.Hook(tagLogrus))
    logger.Info("hello")
}
```

## Mapping

- Levels map as Trace → TRACE, Debug → DEBUG, Info → INFO, Warn → WARN,
  Error → ERROR, Panic → PANIC and Fatal → FATAL.
  `Level(func(logrus.Level) log.Level)` overrides the mapping; `DefaultLevel`
  is exported so a custom mapping can wrap it.
- `Entry.Data` becomes fields (keys sorted for stable output); duration and
  time render as `5s` / RFC 3339, and `error` values become `log.Err`. Other
  values go through `log.Any`.
- The caller is recorded only when the logger has `ReportCaller` enabled.
- `Entry.Context` is used for the gs record, so context fields (trace_id)
  injected there are preserved; an entry without a context falls back to
  `context.Background()`, so nothing is injected.

## Note: the hook is additive

`Hook` is a logrus hook, so logrus still writes each entry to its own
`Out` after the hook runs. To route output only to gs, call
`logger.SetOutput(io.Discard)` in addition to `AddHook`.

## Note: two levels filter

logrus drops a record by its own logger level **before** the hook runs. If gs
should be the only place that decides what is kept, leave the logrus logger at
`TraceLevel` and configure levels on the gs tag instead.

## Installation

```bash
go get go-spring.org/log/adapters/logrus
```

## License

Go-Spring :: Log Adapter :: Logrus is licensed under the
[Apache License 2.0](../../../LICENSE).
