# starter 一致性套件

[English](README.md) | [中文](README_CN.md)

用同一套运行时契约断言所有声明该契约的 server starter：
`starter-go-zero/rest`、`starter-go-zero/zrpc`、`starter-kitex`，以及
`starter-kratos/{grpc,http,ws}`、`starter-goframe/{grpc,http,tcp,ws}`。它们是
`go test` 探针而不是示例：在临时端口上跑真实的 Go-Spring 生命周期，不需要
docker。

## 契约

契约就是所有 server starter 共享的 `Driver` 模型（原来的 `RegisterFunc` / `OptionsFunc`
两个函数 bean 被合成一个 `Driver` bean，其 `CreateServer` 构建 server 并把服务或路由挂上去）。

| 契约 | 证明什么 |
| --- | --- |
| 配置了 family 不需要应用 `Driver` | 全部十类 starter：配置了该 family 后，内建 `DefaultDriver` 负责装配 server，装配期校验通过。空 server 接下来能不能跑由框架自己决定——Kitex 会拒绝（`run: no service`），这里也一并钉住 |
| 无配置、无 bean | 全部十类：完全没配置该 family 的进程能正常通过校验 |
| `driver` 选择 bean | go-zero rest、go-zero zrpc 与 kitex：有两个 `Driver` bean 时，只有 `driver` 点名的那个被构建；另一个的 `CreateServer` 永不执行。kratos/goframe 在各自 starter 的 `conformance_test.go` / `starter_test.go` 中覆盖同一契约 |
| 应用 `Driver` 必须被点名 | kitex：应用 `Driver` 与内建并存却没有 `driver` 键，装配期报歧义并列出两个 bean 名；键指向不存在的 bean 同样报错 |
| 原生配置拥有原生字段 | go-zero：文件里的 `MaxBytes` 由 go-zero 自己的中间件执行；`Health: false` 确实关掉 zrpc 的 health 服务 |
| entry 拥有 endpoint | go-zero：原生文件里的 `Host`/`Port` / `ListenOn` 不会被监听，`addr` 才是 |
| 配置经 `Config` 到达 `Driver` | kitex：`CreateServer` 收到的 name 是不透明的 family 名（`"kitex"`），只用于标签；配置的服务名通过 `Config.Name` 到达 |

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
遵守的契约——它抓到的 `register-func` 未接线 bug 就是它存在的理由。但它只有能
编译、能跑才有价值：`Driver` 改造替换掉了这些测试所依赖的接缝，而没有任何东西
执行这个套件，于是它——连同 contrib 里所有建在那道接缝上的示例——悄悄停止编译，
直到 2026-12-17 才被发现。现在 `scripts/check-all.sh`（只读门禁）会跑它。
