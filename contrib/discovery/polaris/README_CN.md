# Polaris 注册中心(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

通过 **Polaris(北极星)** 实现服务注册与发现,使用
[dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/) 的
`GreetService`,走 **Triple** 协议(protobuf-over-HTTP/2,与 gRPC 线兼容)。
provider 启动时把 `greet.GreetService` 注册进 Polaris;consumer 不去拨打写死的
`host:port`,而是从同一个 Polaris 解析出存活的 provider 地址。

[Polaris](https://polarismesh.cn/) 是腾讯开源的服务治理平台 —— 发现之外还有路由、
限流、熔断 —— 自带 Web 控制台 <http://127.0.0.1:8090>。本示例只用它的发现能力;
更丰富的治理功能都建立在同一批已注册实例之上。

这是 [`..`](..) 下五个兄弟示例之一 —— 注册中心总览见顶层
[README](../README_CN.md)。四个 dubbo-go 示例(etcd / nacos / zookeeper /
polaris)的应用代码形状 **完全一致**,只有 `provider/handler.go` 与
`consumer/main.go` 里的注册中心 option 和 `conf/app.properties` 里的应用名不同。

## 目录结构

```
polaris/
├── idl/greet.proto          # protobuf IDL
├── idl/greet.pb.go          # protoc 生成的消息(请勿编辑)
├── idl/greet.triple.go      # Triple 生成的桩代码(请勿编辑)
├── idl/gen-code.sh          # 从 IDL 重新生成 idl/*.go
├── provider/handler.go      # GreetProvider + Driver bean(starter-dubbo server + 原生注册中心 instance option)
├── provider/main.go         # gs.Run();长期运行,注册进 Polaris
├── provider/conf/app.properties  # provider 配置(监听地址 + 应用名;注册中心是代码里的 option)
├── consumer/main.go         # 自建 dubbo-go client,经 Polaris 发现、调用、断言、退出
├── consumer/conf/app.properties  # consumer 配置(关闭 HTTP server;注册中心与协议是代码里的 option)
├── docker-compose.yml       # 本地 Polaris(standalone)
└── scripts/smoke-test.sh    # 冒烟:拉起 polaris+provider,跑 consumer,拆除
```

## 注册中心配置

注册中心是 dubbo-go 原生 option,两侧传的是同一个:provider 在自己
Driver 的 `CreateServer` 里追加(经 `Config.InstanceOptions()`),consumer 传给自己的 `dubbo.NewInstance`。切换到别的
注册中心就是改这一处。

```go
registry.WithPolaris(), registry.WithAddress("127.0.0.1:8091")
```

`conf/app.properties` 只放 Go-Spring 需要的东西:监听地址与 dubbo 应用名
(`spring.dubbo.api.addr` / `spring.dubbo.api.name`,consumer 用同名传给
`dubbo.WithName`)。consumer 从同一个注册中心解析 `greet.GreetService` ——
这个接口名固化在 Triple 桩代码里。

## 运行

```bash
docker compose up -d          # 或 docker-compose up -d
go run ./provider &           # 长期运行,注册进 Polaris
go run ./consumer             # 经 Polaris 发现并调用
```

consumer 预期输出:

```
Response from discovered provider: Hello, Dubbo-Go!
```

或者一次性冒烟测试:

```bash
bash scripts/smoke-test.sh
```
