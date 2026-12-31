# etcd 注册中心示例(starter-dubbo)

[English](README.md) | [中文](README_CN.md)

通过 **etcd** 实现服务注册与发现,使用
[dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/) 的
`GreetService`,走 **Triple** 协议(protobuf-over-HTTP/2,与 gRPC 线兼容)。
provider 启动时把 `greet.GreetService` 注册进 etcd;consumer 不去拨打写死的
`host:port`,而是从同一个 etcd 解析出存活的 provider 地址。

本示例位于 [`starter-dubbo`](../../README_CN.md) 下,与其他可运行示例并列。
注册中心示例(etcd / nacos / polaris / zookeeper)的应用代码形状 **完全一致**,
只有 `provider/conf/dubbogo.yaml` 与 `consumer/main.go` 里的注册中心配置和
`conf/app.properties` 里的应用名不同。

## 验证

smoke 脚本启动 etcd 和 provider，再运行**不知道地址**的 consumer；consumer 从 etcd 解析出 provider
后完成 Triple 调用，断言往返结果，证明注册与发现链路成立。

## 目录结构

```
examples/discovery-etcd/
├── idl/
│   ├── greet.proto             # protobuf IDL
│   ├── gen.sh                  # 从 IDL 重新生成 idl/proto/*.go
│   └── proto/
│       ├── greet.pb.go             # protoc 生成的消息(请勿编辑)
│       └── greet.triple.go         # Triple 生成的桩代码(请勿编辑)
├── provider/handler.go      # GreetProvider + Server bean(服务注册;注册中心来自 conf/dubbogo.yaml)
├── provider/main.go         # gs.Run();长期运行,注册进 etcd
├── provider/conf/app.properties  # provider 配置(监听地址 + 原生配置文件)
├── provider/conf/dubbogo.yaml    # 应用名 + etcd 注册中心
├── consumer/main.go         # gs 装配的消费方:starter 的 client + 一个 reference bean;断言后退出
├── consumer/conf/app.properties  # consumer 配置(关闭 HTTP server + 原生配置文件)
├── consumer/conf/dubbogo.yaml    # 应用名 + etcd 注册中心
├── docker-compose.yml       # 本地 etcd
└── scripts/smoke-test.sh    # 冒烟:拉起 etcd+provider,跑 consumer,拆除
```

## 注册中心配置

注册中心是 dubbo-go 原生配置块,两侧形状相同:各自把
`spring.dubbo.global.config-file` 指向自己的 `dubbogo.yaml`。

```yaml
dubbo:
  registries:
    etcdv3:
      protocol: etcdv3
      address: 127.0.0.1:2379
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
go run ./provider &           # 长期运行,注册进 etcd
go run ./consumer             # 经 etcd 发现并调用
```

consumer 预期输出:

```
Response from discovered provider: Hello, Dubbo-Go!
```

或者一次性冒烟测试:

```bash
bash scripts/smoke-test.sh
```
