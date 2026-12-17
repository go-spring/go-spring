# starter conformance

[English](README.md) | [中文](README_CN.md)

The same runtime contract, asserted against every server starter that claims it:
`starter-go-zero/rest`, `starter-go-zero/zrpc`, `starter-kitex`,
`starter-kratos/{grpc,http,ws}` and `starter-goframe/{grpc,http,tcp,ws}`. These
are `go test` probes, not examples: they run the real Go-Spring lifecycle on
ephemeral ports and need no docker.

## Contract

The contract is the `Driver` model every server starter shares (the former
`RegisterFunc` / `OptionsFunc` bean pair was replaced by one `Driver` bean whose
`CreateServer` builds the server and mounts services or routes on it).

| Contract | What it proves |
| --- | --- |
| a configured family needs no application `Driver` | all ten starters: once the family is configured, the bundled `DefaultDriver` assembles the server, so wiring validates. What an empty server then does is the framework's own call — Kitex refuses to run one (`run: no service`), pinned here too |
| no configuration, no bean | all ten: a process that does not configure the family validates cleanly |
| `driver` selects the bean | go-zero rest, go-zero zrpc and kitex: with two `Driver` beans, only the one `driver` names is built through; the other's `CreateServer` never runs. kratos/goframe cover the same contract in each starter's own `conformance_test.go` / `starter_test.go` |
| an application `Driver` needs the key | kitex: an application `Driver` beside the bundled one with no `driver` key is an ambiguity at wiring, reported with both bean names; a key naming no bean fails the same way |
| native config owns native fields | go-zero: `MaxBytes` from the file is enforced by go-zero's own middleware, and `Health: false` really disables zrpc's health service |
| the entry owns the endpoint | go-zero: the native file's `Host`/`Port` / `ListenOn` is never served; `addr` is |
| configuration reaches the `Driver` through `Config` | kitex: `CreateServer` is handed the opaque family name (`"kitex"`) for labels only; the configured service name arrives as `Config.Name` |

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
It is only worth anything while it compiles and runs: the `Driver` refactor
replaced the seam these tests were written against, nothing executed the suite,
and it — along with every contrib example built on the seam — silently stopped
building until 2026-12-17. `scripts/check-all.sh` (the read-only gate) runs it now.
