# go-kratos —— gRPC(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个以 Go-Spring 方式驱动的 [go-kratos](https://github.com/go-kratos/kratos)
`Greeter` 示例:`gs.Run()` 掌管生命周期,starter 把 kratos gRPC transport server
注册为 `gs.Server` bean,由应用的 `Driver` 绑定 handler;server 生命周期放在
可复用的 [`starter-kratos/grpc`](../../../starter/starter-kratos) starter 里 ——
它为每个配置的实例注册一个 `gs.Server` bean,而非在 `main()` 里手工接线:
本应用提供 `Driver` bean(`provider/handler.go`),用 `Config.ServerOptions()`
构建 transport server、绑定服务,并把 etcd registrar 作为 `kratos.Option`
原生装到它的 `kratos.App` 上。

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
├── provider/            gs.Run() + starter server 的 Driver bean(handler.go)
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

kratos gRPC server 从 `${spring.kratos-grpc}` 前缀绑定(见
`provider/conf/app.properties`):

| 键 | 默认值 | 含义 |
| --- | --- | --- |
| `spring.kratos-grpc.<name>.name` | `kratos-grpc` | 发布进 etcd 的服务名 |
| `spring.kratos-grpc.<name>.addr` | `0.0.0.0:9000` | gRPC 监听地址(必填,server bean 以它为开关) |
| `spring.kratos-grpc.<name>.timeout` | `1s` | transport 的单请求超时 |
| `kratos.provider.registry.etcd` | `127.0.0.1:2379` | etcd 端点,注入到 provider 的 `Driver` 并传给 `kratos.Registrar`;空 = 直连,不注册 |

etcd 注册同样归应用:`handler.go` 里的 `Driver` 注入 `kratos.provider.registry.etcd`,
构造 `kratos.Registrar(etcd.New(cli))`,作为 `kratos.Option` 传给它的 `kratos.App`。

可观测(tracing/metrics)未接线:`starter-kratos/grpc` 不装任何中间件,本精简示例
也没有传 `kratos.Middleware` 选项;需要时应用可用同样的方式加上 starter-otel 的
`tracing.Server()`。
