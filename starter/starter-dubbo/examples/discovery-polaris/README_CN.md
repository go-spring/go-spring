# Polaris 注册中心示例(starter-dubbo)

[English](README.md) | [中文](README_CN.md)

通过 **Polaris(北极星)** 实现服务注册与发现,使用
[dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/) 的
`GreetService`,走 **Triple** 协议(protobuf-over-HTTP/2,与 gRPC 线兼容)。
provider 启动时把 `greet.GreetService` 注册进 Polaris;consumer 不去拨打写死的
`host:port`,而是从同一个 Polaris 解析出存活的 provider 地址。

[Polaris](https://polarismesh.cn/) 是腾讯开源的服务治理平台 —— 发现之外还有路由、
限流、熔断 —— 自带 Web 控制台 <http://127.0.0.1:8090>。本示例只用它的发现能力;
更丰富的治理功能都建立在同一批已注册实例之上。

本示例位于 [`starter-dubbo`](../../README_CN.md) 下,与其他可运行示例并列。
注册中心示例(etcd / nacos / polaris / zookeeper)的应用代码形状 **完全一致**,
只有 `provider/conf/dubbogo.yaml` 与 `consumer/main.go` 里的注册中心配置和
`conf/app.properties` 里的应用名不同。

## 验证

同上，经 Polaris 注册发现完成 Triple 往返：consumer 从注册中心解析出 provider 地址，
断言的回显证明走的是发现链路，而不是写死的地址。

## 目录结构

```
examples/discovery-polaris/
├── idl/
│   ├── greet.proto             # protobuf IDL
│   ├── gen.sh                  # 从 IDL 重新生成 idl/proto/*.go
│   └── proto/
│       ├── greet.pb.go             # protoc 生成的消息(请勿编辑)
│       └── greet.triple.go         # Triple 生成的桩代码(请勿编辑)
├── provider/handler.go      # GreetProvider + Server bean(服务注册;注册中心来自 conf/dubbogo.yaml)
├── provider/main.go         # gs.Run();长期运行,注册进 Polaris
├── provider/conf/app.properties  # provider 配置(监听地址 + 原生配置文件)
├── provider/conf/dubbogo.yaml    # 应用名 + Polaris 注册中心
├── consumer/main.go         # gs 装配的消费方:starter 提供的 client + 一个 reference bean;断言后退出
├── consumer/conf/app.properties  # consumer 配置(关闭 HTTP server + 原生配置文件)
├── consumer/conf/dubbogo.yaml    # 应用名 + Polaris 注册中心 + consumer 默认值
├── docker-compose.yml       # 本地 Polaris(standalone)
└── scripts/smoke-test.sh    # 冒烟:拉起 polaris+provider,跑 consumer,拆除
```

## 配置说明

Polaris 没有 metadata-report 后端，service-discovery 注册协议无法登记
接口 → 应用的映射。因此两端都使用**接口注册模式**：provider 与 consumer 各自在
`conf/dubbogo.yaml` 设置 `registry-type: interface`。缺任一侧，启动会报
`can not registering mapping to remote cause no metadata report instance found`。

## 注册中心配置

注册中心是 dubbo-go 原生配置块,两侧形状相同:各自把
`spring.dubbo.global.config-file` 指向自己的 `dubbogo.yaml`。切换到别的
注册中心就是改这个块。

```yaml
dubbo:
  registries:
    polaris:
      protocol: polaris
      address: 127.0.0.1:8091
      registry-type: interface
```

消费方不再自建 client:starter 在共享 instance 上提供一个 `*client.Client`,
`consumer/main.go` 只负责把它变成 reference bean:

```go
gs.Provide(greet.NewGreetService)   // 自动注入 *client.Client;Dial 只发生一次
```

`consumer/conf/dubbogo.yaml` 还承载 `consumer:` 默认值(`protocol`、
`request-timeout`),作用于该 client 上的每个 reference。consumer 从同一个
注册中心解析 `greet.GreetService` —— 这个接口名固化在 Triple 桩代码里,
不配置地址。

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
