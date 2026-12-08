# log/adapters/zerolog

[English](README.md) | [中文](README_CN.md)

`log/adapters/zerolog` routes libraries that log through
[github.com/rs/zerolog](https://github.com/rs/zerolog) into the Go-Spring log
pipeline. It is an optional module: the core `go-spring.org/log` package
depends only on the standard library.

zerolog's hook API does not expose a record's fields, so this adapter reads the
JSON lines zerolog emits from the logger's output writer.

## Usage

```go
var tagZerolog = log.RegisterAppTag("zerolog", "")

func main() {
    logger := zerolog.New(zerologadapter.Writer(tagZerolog)).
        With().Timestamp().Caller().Logger()
    logger.Info().Str("k", "v").Msg("hello")
}
```

Wire the adapter as the logger's writer and leave `zerolog.ConsoleWriter` out
of the chain — the adapter reads JSON lines, not console text.

## Mapping

- Level strings map as trace/debug/info/warn/error and fatal/panic → FATAL;
  unknown strings are treated as INFO. `Level(func(string) log.Level)`
  overrides the mapping; `DefaultLevel` is exported so a custom mapping can
  wrap it.
- The adapter reads zerolog's default field names (`level`, `message`,
  `caller`). If the library renames zerolog's package-level field globals,
  pass `FieldNames(level, message, caller)` with the same names.
- `message` becomes the gs message; `time` is dropped (gs stamps the record; a
  renamed timestamp field is kept as a regular field); `caller` is parsed as
  the default `file:line` form when zerolog's `Caller()` is enabled (a custom
  `CallerMarshalFunc` is kept as the file with line 0).
- Remaining JSON fields become gs fields: strings, bools, numbers and nulls
  keep their type (an integer above MaxInt64 stays an exact uint); objects and
  arrays go through `log.Any`. zerolog encodes errors as strings, so an
  `error` field arrives as `log.String`.
- The writer buffers partial writes; a line that is not a JSON object is kept
  as an INFO message rather than dropped. A record whose level is disabled for
  the tag is dropped before the JSON is decoded.
- Records carry no context, so context fields (trace_id) are **not** injected.

## Installation

```bash
go get go-spring.org/log/adapters/zerolog
```

## License

Go-Spring :: Log Adapter :: Zerolog is licensed under the
[Apache License 2.0](../../../LICENSE).
