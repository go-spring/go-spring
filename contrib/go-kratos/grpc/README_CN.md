# go-kratos —— gRPC(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个以 Go-Spring 方式驱动的 [go-kratos](https://github.com/go-kratos/kratos)
`Greeter` 示例:`gs.Run()` 掌管生命周期,应用自己把 kratos gRPC transport server
导出为绑定好 handler 的 `gs.Server` bean;server 生命周期放在
[`starter-kratos/grpc`](../../../starter/starter-kratos) 组件里 —— 它是一个不注册任何
bean 的普通库,而非在 `main()` 里手工接线:本应用自己导出 `gs.Server`
(`provider/handler.go`),通过传给 `NewServer` 的 `ServiceRegister` 绑定服务,并用
`kratos.Registrar` 原生接入 etcd 注册中心。

provider 启动时把自己注册进 **etcd 注册中心**;consumer 从不知道 provider 的 host:port,
而是通过 `discovery:///<name>` 从同一个 etcd 解析出一个存活地址并以 gRPC 拨号。

这是一个可运行的示例,**不是**可复用的 starter 模块。同一 `Greeter` 服务的 HTTP 与
WebSocket 两半在隔壁 [`../http`](../http) 与 [`../ws`](../ws) —— 各自是独立 module,接线
自己的 kratos transport,因此 import 其中一个绝不会拖入其它的依赖。

## 拓扑

```
                ┌──────────────┐
    注册         │     etcd     │    发现
  ┌────────────▶│  :2379       │◀────────────┐
  │  kratos-grpc └──────────────┘ kratos-grpc │
  │  (name)                        (name)     │ 解析 provider 地址
  │                                           │
┌─┴───────────┐        gRPC :9000        ┌────┴────────┐
│  provider   │◀─────────────────────────│  consumer   │
│ gs.Run()    │      SayHello("Kratos")  │ gs.Run()    │
└─────────────┘                          └─────────────┘
```

## 结构

```
grpc/
├── provider/            gs.Run() + 导出的 server bean(handler.go)
│   └── conf/app.properties
├── consumer/            走 etcd 发现的 gRPC 客户端
│   └── conf/app.properties
├── idl/helloworld/v1/   proto + 生成的 stub(gen-code.sh 重新生成)
├── docker-compose.yml   仅 etcd
└── scripts/smoke-test.sh
```

## 运行

```bash
# 1. 启动 etcd。
docker compose up -d

# 2. 启动 provider(把 kratos-grpc 注册进 etcd,监听 gRPC :9000)。
go run ./provider

# 3. 另开一个终端,运行 consumer(发现并通过 gRPC 调用)。
go run ./consumer
# → Response from discovered provider (gRPC): Hello Kratos
```

或一键跑完整回环:

```bash
./scripts/smoke-test.sh
```

## 配置

kratos gRPC server 从 `${spring.kratos.grpc.server}` 前缀绑定(见
`provider/conf/app.properties`):

| 键 | 默认值 | 含义 |
| --- | --- | --- |
| `spring.kratos.grpc.server.name` | `kratos-grpc` | 发布进 etcd 的服务名 |
| `spring.kratos.grpc.server.addr` | `0.0.0.0:9000` | gRPC 监听地址(必填,server bean 以它为开关) |
| `spring.kratos.grpc.server.timeout` | `1s` | transport 的单请求超时 |
| `kratos.provider.registry.etcd` | `127.0.0.1:2379` | etcd 端点,由 provider 自行读取并传给 `kratos.Registrar`;空 = 直连,不注册 |

etcd 注册同样归应用:`handler.go` 依据 `kratos.provider.registry.etcd` 构造
`kratos.Registrar(etcd.New(cli))`,作为 `kratos.Option` 传给 `NewServer`。

可观测(tracing/metrics)未接线:`starter-kratos/grpc` 不装任何中间件,本精简示例
也没有传 `kratos.Middleware` 选项;需要时应用可用同样的方式加上 starter-otel 的
`tracing.Server()`。
