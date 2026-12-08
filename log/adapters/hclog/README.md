# log/adapters/hclog

[English](README.md) | [中文](README_CN.md)

`log/adapters/hclog` routes libraries that log through HashiCorp's
[go-hclog](https://github.com/hashicorp/go-hclog) — Consul, Nomad and Vault
SDKs — into the Go-Spring log pipeline. It is an optional module: the core
`go-spring.org/log` package depends only on the standard library.

## Usage

```go
var tagHclog = log.RegisterRPCTag("hclog", "")

func main() {
    consulCfg := api.DefaultConfig()
    consulCfg.Logger = hclogadapter.Logger(tagHclog)
    // ...
}
```

## Mapping

- Levels map as Trace → TRACE, Debug → DEBUG, Info/NoLevel → INFO, Warn → WARN,
  Error → ERROR; `Off` is dropped. `Level(func(hclog.Level) log.Level)`
  overrides the mapping; `DefaultLevel` is exported so a custom mapping can
  wrap it.
- Args (alternating key/value) become fields and follow hclog's own conversion:
  non-string keys are stringified the way hclog does it, an odd trailing value
  lands under `EXTRA_VALUE_AT_END` (a captured stacktrace becomes a
  `stacktrace` field), `hclog.Format` is applied, and Hex/Octal/Binary/Quote
  render as hclog renders them. Errors become `log.Err` under `error`;
  durations/times render as `5s` / RFC 3339; other values go through `log.Any`.
- `With` mirrors hclog: later keys override earlier ones and keys are sorted,
  so `ImpliedArgs` and the output are deterministic. The logger name is
  recorded as `logger`.
- `IsTrace` / `IsDebug` / ... and `GetLevel` answer from the tag's configured
  level through the same `Level` mapping. `SetLevel` is a **no-op**: the gs log
  configuration owns filtering, so a library cannot change it behind the
  configuration's back.
- `StandardLogger` / `StandardWriter` record every non-empty line at INFO and
  split a multi-line write into separate records. The standard-library options
  are accepted for interface compatibility and ignored.
- hclog calls carry no context, so trace_id is **not** injected. The caller is
  resolved from the stack: direct calls point at the library call site, and
  StandardLogger lines point at the code that called Print/Printf/Println/Output.

## Installation

```bash
go get go-spring.org/log/adapters/hclog
```

## License

Go-Spring :: Log Adapter :: Hclog is licensed under the
[Apache License 2.0](../../../LICENSE).
