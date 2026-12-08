# kitex — protobuf(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个由 **protobuf** IDL 生成的 [Kitex](https://www.cloudwego.io/docs/kitex/)
`EchoService` 示例,并改造成 Go-Spring 的启动与配置方式:由 `gs.Run()` 驱动
生命周期,应用自己把 Kitex server 导出为绑定好 handler 的 `gs.Server` bean,
绑定地址来自 `conf/app.properties`,而非硬编码在 `main()` 里。

因为服务用 protobuf 定义,同一个 provider 在同一端口上同时对外提供**两种**
protobuf 传输:

- **KitexProtobuf** —— Kitex 自有的、承载于 TTHeader 之上的 protobuf 载荷(默认)。
- **gRPC** —— 承载于 HTTP/2 之上的 protobuf。

server 会嗅探每个进来的连接并据此分发,因此 provider 侧无需任何协议相关配置;
consumer 通过 `client.WithTransportProtocol` 在每次调用时选择线上协议。本示例
与 [`../thrift`](../thrift) 的 Thrift 版本互为补充。

它接入 **etcd 注册中心**(通过 `github.com/kitex-contrib/registry-etcd`)实现
真正的**服务注册与发现**:provider 启动时把 `echo` 服务注册进 etcd;consumer
不知道 provider 的 host:port,而是从同一个 etcd 解析出一个存活地址。

这是一个**可运行示例**,并非可复用的 starter 模块。server 生命周期放在可复用的
[`starter-kitex`](../../../starter/starter-kitex) 组件里——它是一个不注册任何
bean 的普通库:本应用自己导出 `gs.Server`(`provider/handler.go`),通过传给
`NewServer` 的 `ServiceRegister` 绑定服务,并用 `server.WithRegistry` 原生接入
etcd 注册中心。
[`starter-kitex`](../../../starter/starter-kitex) 组件里——它是一个不注册任何
bean 的普通库:本应用自己导出 `gs.Server`(`provider/handler.go`),通过传给
`NewServer` 的 `ServiceRegister` 绑定服务,并用 `server.WithRegistry` 原生接入
etcd 注册中心。

## 拓扑

```
                ┌──────────────┐
    注册        │     etcd     │    发现
  ┌────────────▶│  :2379       │◀────────────┐
  │             └──────────────┘             │
  │ service: echo                            │ 解析 provider 地址
  │ → <host>:8888                            │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀── KitexProtobuf ──────│  consumer  │
│ gs.Run()   │◀────── gRPC ───────────│  一次性    │
│ :8888      │──────────────────────▶│ 断言后退出 │
└────────────┘       echo message     └────────────┘
```

## 目录结构

```
contrib/kitex/protobuf/
├── idl/echo.proto           # protobuf IDL
├── idl/echo/...          # Kitex 生成代码(请勿手改)
├── idl/kitex_info.yaml      # 重新生成用的元数据
├── idl/gen-code.sh          # 从 IDL 重新生成 idl/echo/
├── provider/handler.go      # EchoServiceImpl;把 starter-kitex server 导出为 gs.Server,设置 etcd registry
├── provider/main.go         # gs.Run(),长驻并注册到 etcd
├── consumer/main.go         # 通过 etcd 发现,分别用两种传输各调一次,断言后退出
├── conf/app.properties      # provider 配置(${spring.kitex.server})
├── docker-compose.yml       # 本地 etcd
└── scripts/smoke-test.sh    # 冒烟脚本:起 etcd+provider,跑 consumer,自动清理
```

## 如何生成

```bash
# 工具(一次性)
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest

# 从 IDL 生成脚手架(或直接执行 ./idl/gen-code.sh)
kitex -module go-spring.org/kitex/protobuf -service echo idl/echo.proto
```

脚手架会产出 `idl/echo/`、一个空的 `handler.go`,以及直接调用 `svr.Run()`
的 `main.go`。`idl/echo/` 由 provider 与 consumer 共享,且天生同时支持
KitexProtobuf 与 gRPC —— 传输是运行时选择,而非生成期选择。重新执行
`./idl/gen-code.sh` 只会再生成 `idl/echo/`,不会覆盖改造后的 provider/consumer 代码。

## 选择传输协议

provider 与传输无关。consumer 侧:

```go
// KitexProtobuf(默认):不加传输选项。
cli, _ := echoservice.NewClient("echo", client.WithResolver(r))

// gRPC:加上 WithTransportProtocol。
cli, _ := echoservice.NewClient("echo",
    client.WithResolver(r),
    client.WithTransportProtocol(transport.GRPC))
```

`consumer/main.go` 会用两种传输分别调用一次发现到的 provider 并各自断言,
证明同一个 provider 同时讲两种协议。

## 配置

```properties
# 关闭内置 HTTP server,provider 只暴露 Kitex 端点。
spring.http.server.enabled=false

# Kitex 监听地址,经 ${spring.kitex.server} 前缀读取。必填:server bean 以它为开关。
# 这一个端口同时服务 KitexProtobuf 与 gRPC。
spring.kitex.server.addr=:8888

# 注册到 etcd 的服务名,consumer 按同一名字解析。
spring.kitex.server.name=echo

# 不配 compatible-unary-middleware:protobuf 代码生成不带它,与组件默认一致。

# etcd 注册中心地址,由 provider 自行读取并传给 Kitex 的 server.WithRegistry。
# 与 docker-compose.yml 一致。留空则为纯直连 server。
spring.kitex.provider.registry.etcd=127.0.0.1:2379
```

## 可观测(日志 / trace / metric)

`starter-kitex` 不带 tracing、metrics,也不桥接 klog:它构建的是裸 server,
本示例也不再配置三支柱(原有的 `spring.kitex.server.tracing.*` /
`spring.kitex.server.metrics.*` 配置键已删除)。需要它们的应用通过
`StarterKitex.NewServer` 的 `server.Option` 参数传入 kitex-contrib 的 suite,
例如 `obs-opentelemetry` 的 `server.WithSuite(tracing.NewServerSuite(...))`。

唯一保留的落地点是 go-spring 的 root `FileLogger`:应用自身的 go-spring 日志
以 JSON 写入 `logs/provider.log`(需先创建 `logs/` 目录,`scripts/smoke-test.sh`
会创建)。Kitex 的 `klog` 保持默认的 stderr logger。`docker-compose.yml` 仍
带着 Jaeger、Prometheus、Loki、Promtail,供接了 suite 的应用使用;本示例
按现状不会向它们导出任何数据。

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

终端 B —— 启动 consumer(通过 etcd 发现,并用两种传输各调用一次):

```bash
go run ./consumer
```

预期 consumer 输出:

```
[KitexProtobuf] response from discovered provider: Hello, Kitex!
[gRPC] response from discovered provider: Hello, Kitex!
```

或运行一次性冒烟脚本(起 etcd + provider,跑 consumer,然后全部清理):

```bash
bash scripts/smoke-test.sh
```
