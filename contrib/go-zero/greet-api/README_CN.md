# go-zero — HTTP/REST(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个 [go-zero](https://go-zero.dev) `Greet` 示例:桩代码由 `.api` IDL 通过
`goctl api go` 生成,再改造成 Go-Spring 的启动与配置方式 —— 由 `gs.Run()`
驱动生命周期,业务逻辑作为 IoC bean 注入,监听地址取自 `conf/app.properties`,
而不是写死在 `main()` 里。

服务跑在 go-zero 的 **rest.Server**(HTTP 框架)上。由此带来两点差异,都是
有意为之:

- **不接 etcd,没有服务发现。** 与相邻的 `../greet-rpc` 不同,本示例没有
  注册环节。`rest.Server` 不内建服务发现能力 —— 注册中心相关能力只存在于
  go-zero 的 zRPC 层 —— 所以 consumer 直接连固定的 `host:port`。(这里的
  `docker-compose.yml` 只用于拉起可观测后端,并非注册中心;见
  [可观测](#可观测)。)
- **goctl 产物已展平且保持很薄。** 只有 `idl/types.go` 与
  `provider/routes.go` 由 goctl 生成、通过 `idl/gen-code.sh` 重新生成;
  其余部分(`provider/greethandler.go`,以及 `provider/` 下的 `ServiceContext`
  与 `GreetLogic` bean)是手写,让 Greet 业务逻辑得以参与 Go-Spring 的依赖注入。
  goctl 的 `internal/` 脚手架外壳被丢弃 —— 共享 DTO 放在 `idl/`,整个服务端是单个扁平的 `provider/` 包。

这是 go-zero 示例的 HTTP 半边;zRPC/gRPC 那一半 —— 同一个 `Greet` 服务,
但由 `greet.proto` 生成 —— 在旁边的 [`../greet-rpc`](../greet-rpc)。

这是一个**可运行示例**,并非可复用的 starter 模块。`rest.Server` →
`gs.Server` 适配器不再内联在此,而是放在可复用的
[`starter-go-zero/rest`](../../../starter/starter-go-zero) 组件里 —— 它是一个不注册任何
bean 的普通库。本应用自己导出 `gs.Server`(`provider/handler.go`),把路由经传给
`NewServer` 的 `HandlerRegister` 挂上去。

## 目录结构

```
contrib/go-zero/greet-api/
├── idl/greet.api                       # go-zero API IDL
├── idl/gen-code.sh                     # 重新生成 goctl 所有的两份文件
├── idl/types.go                        # goctl 生成的请求/响应结构(请勿手改)
├── provider/routes.go                  # goctl 生成的路由表(请勿手改)
├── provider/greethandler.go            # 手写,解析请求并调用 Logic bean
├── provider/servicecontext.go          # 手写,承载被注入的 Logic bean
├── provider/logic.go                   # 手写,GreetLogic IoC bean
├── provider/handler.go                 # 把 rest.Server 导出为 gs.Server,挂上路由与 Logic
├── provider/main.go                    # gs.Run(),长驻 HTTP server
├── consumer/main.go                    # HTTP POST,断言响应后退出
├── conf/app.properties                # provider 配置(${spring.go-zero.rest.server})
├── docker-compose.yml                 # 可观测后端(prometheus/jaeger/loki/promtail)
├── docker/                            # prometheus.yml + promtail-config.yml
└── scripts/smoke-test.sh              # 冒烟脚本:构建并启动 provider、跑 consumer、断言、自动清理
```

## 如何生成

```bash
# 工具(一次性)
go install github.com/zeromicro/go-zero/tools/goctl@latest

# 从 IDL 生成整棵脚手架
goctl api go -api idl/greet.api -dir <tmp>/gen --style gozero
```

`idl/gen-code.sh` 会在一个父模块名为 `greetapi` 的临时工作区里执行同样的命令,并且**只**
把 `idl/types.go` 与 `provider/routes.go` 挑出来放到项目里(并把 goctl 的
`internal/` 导入路径改写为模块根路径)。
goctl 生成的其余部分 —— `greet.go`(main)、`etc/greet.yaml`、`internal/config`、
`provider/servicecontext.go`、`provider/logic.go` 对应文件、
`provider/greethandler.go` —— 有意不采纳:生命周期与配置交由 Go-Spring
管理,业务逻辑住在一个 Go-Spring bean 里,而不是每次请求都 `NewGreetLogic()`。

## 改造:原生 go-zero → Go-Spring

| 关注点   | 原生 go-zero REST 脚手架                       | Go-Spring 版本                                                            |
| -------- | ---------------------------------------------- | -------------------------------------------------------------------------- |
| 启动     | `main()` 中 `server.Start()` 阻塞              | starter 的 `RestServer` 实现 `gs.Server`,由 `gs.Run()` 驱动 Run/Stop      |
| handler  | `handler.RegisterHandlers(server, svcCtx)`     | 应用的 `NewServer(cfg, *GreetLogic)` 挂上 `RegisterHandlers`,导出为 `gs.Server` |
| 业务逻辑 | `logic.NewGreetLogic(ctx, svcCtx).Greet(req)`  | `GreetLogic` 是单例 IoC bean,ServiceContext 只是把它带进 handler         |
| 是否启用 | 总是开启                                       | 通过 `gs.OnProperty` 以 `addr` 为开关                                       |
| 配置来源 | 写死在 `etc/greet.yaml`                        | 取自 `conf/app.properties` 的 `${spring.go-zero.rest.server}`             |
| 服务注册 | 无(REST 无发现能力)                          | 无 —— 需要注册中心请看相邻的 `greet-rpc`                                  |
| 关停     | 进程自持                                       | 由 Go-Spring 协调优雅关停(SIGTERM → `Stop()`)                             |

## 配置

```properties
# 关闭 Go-Spring 内置 HTTP server,provider 只暴露下面绑定的 go-zero rest.Server。
spring.http.server.enabled=false

# go-zero rest.Server 配置,由 starter-go-zero/rest 经 ${spring.go-zero.rest.server} 前缀读取。
# addr 必填:server bean 以它为开关。
spring.go-zero.rest.server.name=greet
spring.go-zero.rest.server.addr=0.0.0.0:8888
```

## 可观测

`starter-go-zero/rest` 不带可观测,也不桥接 logx:它构建的是裸 `rest.Server`,
本示例也不再配置三支柱(原有的 `spring.go-zero.rest.server.{tracing,metrics,log}.*`
配置键已删除)。go-zero 仍会在 `rest.MustNewServer` 内部经
`service.ServiceConf.SetUp()` 原生接线 —— 需要它们的应用通过传给 `NewServer` 的
`configure` 回调填充 `rest.RestConf`(`Telemetry`、`DevServer`、`Log`);本示例不填。

唯一保留的落地点是 go-spring 的 root `FileLogger`:应用自身的 go-spring 日志
以 JSON 写入 `logs/provider.log`(需先创建 `logs/` 目录,`scripts/smoke-test.sh`
会创建)。go-zero 的 logx 保持默认的 console writer。`docker-compose.yml` 仍
带着 Jaeger、Prometheus、Loki、Promtail,供填了 `RestConf` 的应用使用;本示例
按现状不会向它们导出任何数据,冒烟脚本也不再断言 `/metrics`。

## 运行

终端 A —— 启动 provider(长驻;先创建 `logs/`,root `FileLogger` 写在那里):

```bash
mkdir -p logs
go run ./provider
```

终端 B —— 启动 consumer(直接 HTTP 调用,自我断言):

```bash
go run ./consumer
```

consumer 预期输出:

```
Response from provider: Hello, go-zero!
```

或一键冒烟(启动 provider、跑 consumer、自动清理):

```bash
bash scripts/smoke-test.sh
```
