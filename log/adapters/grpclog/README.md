# log/adapters/grpclog

[English](README.md) | [中文](README_CN.md)

`log/adapters/grpclog` routes gRPC's internal log output (`grpclog`: resolver,
transport and balancer events) into the Go-Spring log pipeline. It is an
optional module: the core `go-spring.org/log` package depends only on the
standard library.

## Usage

```go
var tagGrpc = log.RegisterRPCTag("grpc", "")

func main() {
    grpclogadapter.Install(tagGrpc) // grpclog.SetLoggerV2(grpclogadapter.New(tagGrpc))
    // ...
}
```

The grpclog logger is global and not mutex-protected: install it before any
gRPC code runs. `GRPC_GO_LOG_SEVERITY_LEVEL` and
`GRPC_GO_LOG_VERBOSITY_LEVEL` only configure gRPC's default logger; once this
adapter is installed they have no effect.

## Mapping

- Info/Warning/Error map to INFO/WARN/ERROR; the `ln` and `f` variants use the
  same levels with `fmt.Sprintln` / `fmt.Sprintf` semantics (the trailing
  newline is trimmed).
- gRPC's `V(l)` is one threshold (`l <= verbosity`). The adapter derives that
  threshold from the tag: TRACE → unlimited, DEBUG → 1, anything else → 0
  (gRPC's default). This keeps `V(0)` on regardless of severity, keeps `V`
  monotone for every level range, and leaves the `V(2)` logs off until the tag
  is raised to TRACE. `Verbosity(func(*log.Tag) int)` overrides the
  derivation; `DefaultVerbosity` is exported so a custom one can wrap it. A
  `V`-gated line is still recorded at its method's severity (usually INFO):
  opening the gate does not relabel the record.
- Fatal logs at FATAL and then exits with status 1, matching gRPC's contract.
  If the tag is configured with an async logger, the process may exit before
  the FATAL record is flushed — give the tag a synchronous logger. The record
  is still filtered by the tag's level range like every other record: a range
  that excludes FATAL drops it while the process still exits.
- grpclog calls carry no context, so trace_id is **not** injected. The caller
  is resolved from the stack, so file/line point at the gRPC internal call site
  (or at your own code when you call the logger directly). Calls made through
  grpclog's package-level helpers (`grpclog.Infof`, ...) are attributed to that
  forwarder; gRPC itself logs through component loggers, so this affects
  external callers only.
- The adapter also implements `grpclog.DepthLoggerV2`. gRPC's component loggers
  (`grpclog.Component`, used throughout grpc-go) log through the Depth methods;
  implementing them keeps caller attribution at the real call site instead of
  grpclog's internal forwarder, and the component name stays in the message.

## Installation

```bash
go get go-spring.org/log/adapters/grpclog
```

## License

Go-Spring :: Log Adapter :: Grpclog is licensed under the
[Apache License 2.0](../../../LICENSE).
