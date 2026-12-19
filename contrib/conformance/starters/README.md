# starter conformance

[English](README.md) | [中文](README_CN.md)

The same runtime contract, asserted against every server starter that claims it:
`starter-go-zero/rest`, `starter-go-zero/zrpc`, `starter-kitex`,
`starter-kratos/{grpc,http,ws}` and `starter-goframe/{grpc,http,tcp,ws}`. These
are `go test` probes, not examples: they run the real Go-Spring lifecycle on
ephemeral ports and need no docker.

## Contract

The contract is the `Server` bean model every server starter shares: the
application provides one `Server` bean per server, named after its entry (or
after the family when a process holds one server), whose `Build` assembles the
`Instance` and mounts services or routes on it; the starter contributes the
standard assembly (`NewInstance`) and the lifecycle.

| Contract | What it proves |
| --- | --- |
| a configured entry needs its `Server` bean | all ten starters: once the family is configured, an application that contributes no `Server` bean named after the entry fails validation, and the error names the bean it looked for |
| the bean must carry the entry's name | go-zero rest, go-zero zrpc and kitex: a `Server` bean under any other name serves nothing, and validation fails naming the family. kratos/goframe cover the same contract in each starter's own `starter_test.go` |
| no configuration, no bean | all ten: a process that does not configure the family validates cleanly |
| the bean owns the assembly | go-zero rest, go-zero zrpc and kitex: the server serves on the configured addr through the application's bean, and the bean's `Build` ran |
| an empty server is the framework's call | kitex: the standard assembly with no service registered fails at Run with Kitex's own `run: no service` |
| native config owns native fields | go-zero: `MaxBytes` from the file is enforced by go-zero's own middleware, and `Health: false` really disables zrpc's health service |
| the entry owns the endpoint | go-zero: the native file's `Host`/`Port` / `ListenOn` is never served; `addr` is |
| configuration reaches the bean through `Config` | kitex: `Build` is handed the family name (`"kitex"`) for labels only; the configured service name arrives as `Config.Name` |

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
It is only worth anything while it compiles and runs: a change to the seam
these tests are written against leaves them uncompilable, and nothing executed the suite,
and it — along with every contrib example built on the seam — silently stopped
building until 2026-12-17. `scripts/check-all.sh` (the read-only gate) runs it now.
