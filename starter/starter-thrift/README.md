# starter-thrift

[English](README.md) | [中文](README_CN.md)

Runs Apache Thrift inside a Go-Spring application. The module ships the `server`
direction: each `${spring.thrift.<name>}` entry becomes one `gs.Server` bean,
assembled by the application's `Server` bean named after the entry.

| Sub-package | Key family | What it provides |
| --- | --- | --- |
| [`server`](server/README.md) | `spring.thrift.<name>` | one `gs.Server` bean per entry around `TSimpleServer`; listener lifecycle, wire settings (protocol / transport / buffer) and TLS; the processor is the `Server` bean's |

```bash
go get go-spring.org/starter-thrift
```

```go
import StarterThriftServer "go-spring.org/starter-thrift/server"
```
