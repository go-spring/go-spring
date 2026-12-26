# starter-thrift

[English](README.md) | [中文](README_CN.md)

在 Go-Spring 应用里运行 Apache Thrift。本 module 提供 `server` 方向：每个
`${spring.thrift.<name>}` 条目变成一个 `gs.Server` bean，由应用提供的与条目同名的
`Server` bean 装配。

| 子包 | 键族 | 提供内容 |
| --- | --- | --- |
| [`server`](server/README_CN.md) | `spring.thrift.<name>` | 每个条目一个基于 `TSimpleServer` 的 `gs.Server` bean；监听生命周期、线格式设置（protocol / transport / buffer）与 TLS；processor 归 `Server` bean |

```bash
go get go-spring.org/starter-thrift
```

```go
import StarterThriftServer "go-spring.org/starter-thrift/server"
```
