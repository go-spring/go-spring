# starter 一致性套件

[English](README.md) | [中文](README_CN.md)

用同一套运行时契约断言所有声明该契约的 server starter：
`starter-go-zero/rest`、`starter-go-zero/zrpc`、`starter-kitex`，以及
`starter-kratos/{grpc,http,ws}`、`starter-goframe/{grpc,http,tcp,ws}`。它们是
`go test` 探针而不是示例：在临时端口上跑真实的 Go-Spring 生命周期，不需要
docker。

## 契约

| 契约 | 证明什么 |
| --- | --- |
| `RegisterFunc` 必填 | 全部十类 starter：配置了该 family 后，启动失败并报出包含 `RegisterFunc` 的错误，而不是静默不服务 |
| 无配置、无 bean | 全部十类：完全没配置该 family 的进程能正常通过校验 |
| `register-func` 选择 bean | 本套件覆盖 go-zero 与 kitex；kratos/goframe 在各自 starter 的 `conformance_test.go` / `starter_test.go` 中覆盖同一契约 |
| 原生配置拥有原生字段 | go-zero：文件里的 `MaxBytes` 由 go-zero 自己的中间件执行；`Health: false` 确实关掉 zrpc 的 health 服务 |
| entry 拥有 endpoint | go-zero：原生文件里的 `Host`/`Port` / `ListenOn` 不会被监听，`addr` 才是 |
| `name` 到达 seam | Kitex：`RegisterFunc` 收到配置的服务名 |

Kitex 没有运行时配置文件格式，因此原生文件相关的两行不适用于它；它的原生
配置是 `server.Option`，由示例覆盖。

## 运行

在本目录执行：

```bash
go test ./starters/...
```

套件属于 workspace，直接从本地模块解析 starter。每个测试绑定临时端口，并通过
Go-Spring 自己的生命周期关闭应用。

## 为什么放在这里

starter 自己的测试验证内部实现，每个示例验证某个框架的一条 happy path。这个
套件钉住所有 starter 必须共享的属性，避免改其中一个时悄悄丢掉其余 starter 仍
遵守的契约——它抓到的 `register-func` 未接线 bug 就是它存在的理由。
