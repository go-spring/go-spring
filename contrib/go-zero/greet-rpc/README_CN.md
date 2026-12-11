# go-zero — zRPC/gRPC(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个 [go-zero](https://go-zero.dev) `Greet` 示例:桩代码由 **protobuf** IDL
通过 `goctl rpc protoc` 生成,再改造成 Go-Spring 的启动与配置方式 —— 由
`gs.Run()` 驱动生命周期,handler 作为 IoC bean 注入,监听地址取自
`conf/app.properties`,而不是写死在 `main()` 里。

服务跑在 **zRPC**(go-zero 的 gRPC 层)之上,并接入 **etcd 注册中心** 做真实的
**服务注册与发现**:provider 启动时把 `greet.rpc` 这个 key 注册进 etcd;
consumer 不知道 provider 的 host:port,而是从同一 etcd 解析出可用地址再发起
调用。

这是 go-zero 示例中的 RPC 半边。HTTP/REST 那一半 —— 同一个 `Greet` 服务,
但由 `.api` 文件通过 `goctl api go` 生成 —— 在旁边的
[`../greet-api`](../greet-api)。

这是一个**可运行示例**,并非可复用的 starter 模块。`zrpc.RpcServer` →
`gs.Server` 适配器不再内联在此,而是放在可复用的
[`starter-go-zero/zrpc`](../../../starter/starter-go-zero) starter 里 —— 它为每个配置的
实例注册一个 `gs.Server` bean。本应用提供 `Driver` bean(`provider/handler.go`):
zrpc 没有注册句柄,所以 Driver 用 `zrpc.MustNewServer(c.RpcServerConf(), register)`
自行构建 server,设置 `conf.Etcd` 发布到 etcd,并在 `register` 里绑定服务。

## 拓扑

```
                ┌──────────────┐
    注册        │     etcd     │    发现
  ┌────────────▶│  :2379       │◀────────────┐
  │  greet.rpc  └──────────────┘  greet.rpc  │
  │             (key)              (key)     │ 解析 provider 地址
  │ → grpc://<host>:8081                     │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀───────── RPC ─────────│  consumer  │
│ gs.Run()   │      Greet(name)       │  一次性调用 │
│ :8081      │──────────────────────▶│  断言后退出 │
└────────────┘       echo name        └────────────┘
```

## 目录结构

```
contrib/go-zero/greet-rpc/
├── idl/greet.proto         # Protobuf IDL
├── idl/gen-code.sh         # 基于 idl/greet.proto 通过 goctl 重新生成 idl/ 桩代码
├── idl/greet.pb.go         # protoc 生成的消息(请勿手改)
├── idl/greet_grpc.pb.go    # protoc 生成的 gRPC 桩代码(请勿手改)
├── provider/handler.go     # 把 zrpc server 导出为 gs.Server,发布到 etcd,绑定 GreetProvider
├── provider/main.go        # gs.Run(),长驻并注册到 etcd
├── consumer/main.go        # 通过 etcd 发现 provider,调用并断言后退出
├── conf/app.properties     # provider 配置(${spring.go-zero-zrpc})
├── docker-compose.yml      # etcd + 可观测后端(prometheus/jaeger/loki/promtail)
├── docker/                 # prometheus.yml + promtail-config.yml
└── scripts/smoke-test.sh   # 冒烟脚本:起 etcd+provider,跑 consumer,断言后清理
```

## 如何生成

```bash
# 工具(一次性)
go install github.com/zeromicro/go-zero/tools/goctl@latest
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# 从 IDL 生成 idl/ 桩代码(或直接执行 ./idl/gen-code.sh)
goctl rpc protoc idl/greet.proto --go_out=./idl --go-grpc_out=./idl --zrpc_out=<tmp>
```

`goctl rpc protoc` 默认还会在 `--zrpc_out` 下生成 `etc/*.yaml` 与
`internal/{config,logic,server,svc}` 目录树,那本来是原生 go-zero 项目用来
托管生命周期与配置的部分;本示例把它整个丢弃,只保留 `idl/` 产物 —— 生命周期
与配置交由 Go-Spring 管理。`idl/gen-code.sh` 把 `--zrpc_out` 指向一个 `mktemp -d`
的临时目录并在退出时删除,重跑不会影响手写的 provider/consumer。

## 改造:原生 go-zero → Go-Spring + 注册发现

| 关注点   | 原生 go-zero zRPC 脚手架                    | Go-Spring 版本(zRPC + etcd)                                                       |
| -------- | ------------------------------------------ | ----------------------------------------------------------------------------------- |
| 启动     | `main()` 中 `server.Start()` 阻塞          | starter 为每个实例注册一个 `gs.Server` bean,由 `gs.Run()` 驱动 Run/Stop            |
| handler  | `server.RegisterGreetServer(srv, logic)`   | 应用自己的 `Driver` bean(`driver` 键),在 `CreateServer` 里注册服务                      |
| 是否启用 | 总是开启                                       | 每个 `spring.go-zero-zrpc.<name>` 条目一个 `gs.Server` bean(`driver`、`addr`)      |
| 监听地址 | 写死在 YAML                                | 取自 `conf/app.properties` 的 `${spring.go-zero-zrpc.<name>.addr}`                 |
| 服务注册 | main 中直接构造 zrpc.RpcServerConf         | 应用的 `Driver` 注入 `gozero.provider.registry`,配了就设置 `conf.Etcd` |
| 关停     | 进程自持                                   | 由 Go-Spring 协调优雅关停(SIGTERM → `Stop()`,注销 etcd 注册)                     |

`starter-go-zero/zrpc` 里的适配器是关键:`zrpc.RpcServer.Start()` 会绑定监听
端口、把 provider 注册进 etcd 后永久阻塞,因此将其放到一个仅在
`sig.TriggerAndWait()` 之后启动的 goroutine 中运行,`Run` 则阻塞在一个 done
channel 上,由 `Stop()` 关闭它,`Run` 返回后由 Go-Spring 完成关停。

## 配置

```properties
# 关闭内置 HTTP server,provider 只暴露 zRPC 端点。
spring.http.server.enabled=false

# zRPC 监听地址,由 starter-go-zero/zrpc 经 ${spring.go-zero-zrpc} 前缀读取。
# addr 必填:server bean 以它为开关。
spring.go-zero-zrpc.api.name=greet-rpc
spring.go-zero-zrpc.api.addr=0.0.0.0:8081

# etcd 注册中心地址与 key,注入到 provider 的 Driver,在其 CreateServer 里填进 zrpc 原生的
# EtcdConf。与 docker-compose.yml 一致。地址留空则为纯直连 server。
gozero.provider.registry=127.0.0.1:2379
gozero.provider.key=greet.rpc
```

## 可观测

`starter-go-zero/zrpc` 不带可观测,也不桥接 logx:它构建的是裸 `zrpc.RpcServer`,
本示例也不再配置三支柱(原有的 `spring.go-zero-zrpc.{tracing,metrics,log}.*`
配置键已删除)。go-zero 仍会在 `zrpc.MustNewServer` 内部经
`service.ServiceConf.SetUp()` 原生接线 —— 需要它们的应用在自己的 `Driver` 里
填充 `zrpc.RpcServerConf`(`Telemetry`、`DevServer`、`Log`);本示例不填。

唯一保留的落地点是 go-spring 的 root `FileLogger`:应用自身的 go-spring 日志
以 JSON 写入 `logs/provider.log`(需先创建 `logs/` 目录,`scripts/smoke-test.sh`
会创建)。go-zero 的 logx 保持默认的 console writer。`docker-compose.yml` 仍
带着 Jaeger、Prometheus、Loki、Promtail,供填了 `RpcServerConf` 的应用使用;本示例
按现状不会向它们导出任何数据,冒烟脚本也不再断言 `/metrics`。

## 运行

先起注册中心(并创建 root `FileLogger` 要写入的日志目录):

```bash
docker compose up -d      # 或 docker-compose up -d
mkdir -p logs
```

终端 A —— 启动 provider(长驻,注册进 etcd):

```bash
go run ./provider
```

终端 B —— 启动 consumer(从 etcd 发现并调用):

```bash
go run ./consumer
```

consumer 预期输出:

```
Response from discovered provider: Hello, go-zero!
```

或一键冒烟(自动起 etcd + provider、跑 consumer、清理):

```bash
bash scripts/smoke-test.sh
```
