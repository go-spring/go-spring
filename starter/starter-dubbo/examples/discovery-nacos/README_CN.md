# Nacos 注册中心示例(starter-dubbo)

[English](README.md) | [中文](README_CN.md)

通过 **Nacos** 实现服务注册与发现,使用
[dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/) 的
`GreetService`,走 **Triple** 协议(protobuf-over-HTTP/2,与 gRPC 线兼容)。
provider 启动时把 `greet.GreetService` 注册进 Nacos;consumer 不去拨打写死的
`host:port`,而是从同一个 Nacos 解析出存活的 provider 地址。

Nacos 既是注册中心 **也是** 配置中心;运行示例后可在自带控制台
<http://127.0.0.1:8848/nacos>(默认账号 `nacos`/`nacos`)里查看已注册的实例。

本示例位于 [`starter-dubbo`](../../README_CN.md) 下,与其他可运行示例并列。
注册中心示例(etcd / nacos / polaris / zookeeper)的应用代码形状 **完全一致**,
只有 `provider/conf/dubbogo.yaml` 与 `consumer/main.go` 里的注册中心配置和
`conf/app.properties` 里的应用名不同。

## 验证

同上，经 Nacos 注册发现完成 Triple 往返；脚本启动进程前会直接探测 Nacos 的 gRPC 通道(9848)，
因为 HTTP 健康端点会更早就绪，而 dubbo-go 不会重试配置读取。

## 目录结构

```
examples/discovery-nacos/
├── idl/greet.proto          # protobuf IDL
├── idl/greet.pb.go          # protoc 生成的消息(请勿编辑)
├── idl/greet.triple.go      # Triple 生成的桩代码(请勿编辑)
├── idl/gen-code.sh          # 从 IDL 重新生成 idl/*.go
├── provider/handler.go      # GreetProvider + RegisterFunc(服务注册;注册中心来自 conf/dubbogo.yaml)
├── provider/main.go         # gs.Run();长期运行,注册进 Nacos
├── provider/conf/app.properties  # provider 配置(监听地址 + 原生配置文件)
├── provider/conf/dubbogo.yaml    # 应用名 + Nacos 注册中心
├── consumer/main.go         # gs 装配的消费方:starter 的 client + 一个 reference bean;断言后退出
├── consumer/conf/app.properties  # consumer 配置(关闭 HTTP server + 原生配置文件)
├── consumer/conf/dubbogo.yaml    # 应用名 + Nacos 注册中心
├── docker-compose.yml       # 本地 Nacos(standalone)
└── scripts/smoke-test.sh    # 冒烟:拉起 nacos+provider,跑 consumer,拆除
```

## 注册中心配置

注册中心是 dubbo-go 原生配置块,两侧形状相同:各自把
`spring.dubbo.global.config-file` 指向自己的 `dubbogo.yaml`。

```yaml
dubbo:
  registries:
    nacos:
      protocol: nacos
      address: 127.0.0.1:8848
```

消费方不再自建 client:starter 在共享 instance 上提供一个 `*client.Client`,
`consumer/main.go` 只负责把它变成 reference bean:

```go
gs.Provide(greet.NewGreetService)   // 自动注入 *client.Client;Dial 只发生一次
```

consumer 从同一个注册中心解析 `greet.GreetService` ——
这个接口名固化在 Triple 桩代码里。

## 运行

```bash
docker compose up -d          # 或 docker-compose up -d
go run ./provider &           # 长期运行,注册进 Nacos
go run ./consumer             # 经 Nacos 发现并调用
```

consumer 预期输出:

```
Response from discovered provider: Hello, Dubbo-Go!
```

或者一次性冒烟测试:

```bash
bash scripts/smoke-test.sh
```

## 验证状态(已知阻塞)

截至 2026-12-13，本轮冒烟测试的改动**尚未完成端到端验证**。

故障已复现并定位：Nacos 2.x 的 HTTP readiness 端点会先于 gRPC 通道（8848+1000）可用，
而 provider 写 `interface -> application` 映射、consumer 读发现结果都要经过该通道。SDK 的启动连接只
在几毫秒内尝试几次就放弃，dubbo-go 不会重试，于是映射缺失，consumer 报 `No provider available`。
本轮改动新增了 `scripts/wait-nacos`（用真实的 gRPC 读写做探针）和 consumer 调用重试；两者能通过
`go build` / `go vet`，但完整 smoke 还没有跑通。

阻塞点在环境，不在示例：`nacos/nacos-server:v2.3.2` 只有 amd64 镜像，在使用者的 arm64 机器上模拟运行
时冷启动会挂住；`docker restart` 之后约 45 秒可就绪。请在 amd64 环境（或确认容器已完全就绪）下验证后，
再把该示例当作已验证。在此之前不要把它标记为通过。
