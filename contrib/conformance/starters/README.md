# starter conformance

[English](README.md) | [中文](README_CN.md)

The same runtime contract, asserted against every server starter that claims it:
`starter-go-zero/rest`, `starter-go-zero/zrpc`, `starter-kitex`,
`starter-kratos/{grpc,http,ws}` and `starter-goframe/{grpc,http,tcp,ws}`. These
are `go test` probes, not examples: they run the real Go-Spring lifecycle on
ephemeral ports and need no docker.

## Contract

| Contract | What it proves |
| --- | --- |
| `RegisterFunc` is required | all ten starters: once the family is configured, startup fails with an error naming `RegisterFunc` instead of serving nothing |
| no configuration, no bean | all ten: a process that does not configure the family validates cleanly |
| `register-func` selects the bean | go-zero and kitex here; kratos/goframe cover the same contract in each starter's own `conformance_test.go` / `starter_test.go` |
| native config owns native fields | go-zero: `MaxBytes` from the file is enforced by go-zero's own middleware, and `Health: false` really disables zrpc's health service |
| the entry owns the endpoint | go-zero: the native file's `Host`/`Port` / `ListenOn` is never served; `addr` is |
| the `name` reaches the seam | Kitex: the `RegisterFunc` is handed the configured service name |

Kitex has no runtime config-file format, so the native-file rows do not apply to
it; its native configuration is `server.Option` and is covered by the examples.

## Running

From this directory:

```bash
go test ./starters/...
```

The suite is part of the workspace, so it resolves the starters from the local
modules. Every test binds an ephemeral port and shuts the application down
through Go-Spring's own lifecycle.

## Why it lives here

A starter's own tests verify its internals; each example verifies one
framework's happy path. This suite pins the properties the starters must share,
so a future edit to one starter cannot silently drop a contract the others
still honor — the `register-func` wiring bug it caught is the reason it exists.
