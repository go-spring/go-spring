# go-zero — WebSocket（Go-Spring 风格）

[English](README.md) | [中文](README_CN.md)

一个 [go-zero](https://go-zero.dev) 的 `Greet` 示例，通过 **WebSocket** 提供服务，
并按 Go-Spring 的方式启动与配置：`gs.Run()` 驱动生命周期，业务逻辑是一个 IoC bean，
监听地址来自 `conf/app.properties` 而非在 `main()` 中硬编码。

这是 `contrib/go-zero/` 下的第三个协议子项目，与
[`../greet-api`](../greet-api)（HTTP）和 [`../greet-rpc`](../greet-rpc)（zRPC/gRPC）
并列。WebSocket 单独立一个示例是因为：它是 go-zero 在 `rest.Server` 之上
唯一暴露的**非** HTTP 请求/响应范式，而且它天然带来一种 `.api` DSL 无法表达的形态
（长连接、按帧循环处理）。

由此产生两个结论，都是有意的：

- **没有 etcd、没有服务发现。** WS 复用 `rest.Server`，与 `greet-api` 一致。
  go-zero 的注册中心逻辑只存在于 zRPC 层，因此 consumer 直接连接固定的
  `host:port`。
- **没有 goctl 生成的文件。** goctl 的 `.api` DSL 只理解请求/响应式 HTTP 接口，
  无法描述 WS 路由或帧类型。这里所有文件都是手写的：帧类型放在 `idl/greet.go`，
  升级循环与 `GreetLogic` bean 放在 `provider/handler.go`。
  `idl/gen-code.sh` 是一个明确的 no-op，仅用于与两个兄弟子项目保持相同的入口约定。

这是一个可运行的示例，**不是**可复用的 starter 模块。`rest.Server` →
`gs.Server` 适配器不再内联在此，而是放在可复用的
[`starter-go-zero/rest`](../../../starter/starter-go-zero) 组件里（与 `greet-api`
用的是同一个）—— 它是一个不注册任何 bean 的普通库。本应用自己导出 `gs.Server`
（`provider/handler.go`），经传给 `NewServer` 的 `HandlerRegister` 挂上会升级为
WebSocket 的路由。

## 目录结构

```
contrib/go-zero/greet-ws/
├── idl/gen-code.sh                     # 说明性 no-op（go-zero WS 无 IDL 生成）
├── idl/greet.go                        # 手写：WS 帧载荷（JSON），即“IDL”
├── provider/handler.go                 # 手写：导出 rest.Server 为 gs.Server、WS 升级循环、GreetLogic bean
├── provider/main.go                    # gs.Run()；常驻进程
├── consumer/main.go                    # WS 拨号，断言 echo，退出
├── conf/app.properties                 # provider 配置（${spring.go-zero.rest.server}）
├── docker-compose.yml                  # 可观测后端（prometheus/jaeger/loki/promtail）
├── docker/                             # prometheus.yml + promtail-config.yml
└── scripts/smoke-test.sh               # 冒烟测试：起 provider → 跑 consumer → 断言 → 收尾
```

## WebSocket 与 `greet-api` / `greet-rpc` 的差异

| 关注点      | `greet-api`（.api HTTP）                       | `greet-rpc`（zRPC/gRPC）                    | `greet-ws`（本项目）                                                       |
| ----------- | ---------------------------------------------- | ------------------------------------------- | -------------------------------------------------------------------------- |
| 服务器      | `rest.Server`                                  | `zrpc.RpcServer`                            | `rest.Server`（与 greet-api 相同）                                         |
| IDL / 代码生成 | `greet.api` + `goctl api go`                | `greet.proto` + `goctl rpc protoc`          | 无 — go-zero 的 WS 没有 IDL                                                |
| 传输形态    | 一次 HTTP 请求 → 一次响应，连接可池化          | 一次 gRPC 调用 → 一次响应，HTTP/2 多路复用  | 一条 TCP 连接被升级，双向持续按帧收发直到关闭                              |
| Handler 形态| 解析 → 调 logic → JSON 渲染                    | proto 生成的方法                            | upgrade → `conn.ReadMessage` for 循环 → 每帧分发                           |
| 服务发现    | 无（rest.Server 没有注册中心）                 | 通过 zRPC 的 `EtcdConf` 走 etcd             | 无（WS 继承了 rest.Server 的限制）                                         |
| Consumer    | `http.Post` + JSON 解码                        | zRPC 客户端，resolver `etcd://…`            | `websocket.Dialer.Dial` + 一次帧交换                                       |
| 启动        | `RestServer` 实现 `gs.Server`；`gs.Run()` 驱动 | `RpcServer` 实现 `gs.Server`；`gs.Run()` 驱动 | 与 greet-api 完全一致 —— 共用同一 starter 适配器                           |

适配器代码位于 `starter-go-zero/rest`，因此与 `greet-api` 逐字共用:
WebSocket 由**同一个** `rest.Server` 承载；变化的只是注册进去的
`HandlerRegister` bean 内部行为 —— 调 `httpx.OkJsonCtx`（HTTP）还是升级为 WS。

## 配置

```properties
# 关闭 Go-Spring 内置 HTTP 服务器；provider 只暴露下面绑定的 go-zero rest.Server。
spring.http.server.enabled=false

# go-zero rest.Server 设置，由 starter-go-zero/rest 经 ${spring.go-zero.rest.server} 前缀读取。
# addr 必填：server bean 以它为开关。端口 8890（而非 greet-api 的 8888），以便两个示例可
# 并存运行不冲突。
spring.go-zero.rest.server.name=greet-ws
spring.go-zero.rest.server.addr=0.0.0.0:8890
```

## 可观测

`starter-go-zero/rest` 不带可观测，也不桥接 logx：它构建的是裸 `rest.Server`，
本示例也不再配置三支柱（原有的 `spring.go-zero.rest.server.{tracing,metrics,log}.*`
配置键已删除）。go-zero 仍会在 `rest.MustNewServer` 内部经
`service.ServiceConf.SetUp()` 原生接线 —— 需要它们的应用通过传给 `NewServer` 的
`configure` 回调填充 `rest.RestConf`（`Telemetry`、`DevServer`、`Log`）；本示例不填。

唯一保留的落地点是 go-spring 的 root `FileLogger`：应用自身的 go-spring 日志
以 JSON 写入 `logs/provider.log`（需先创建 `logs/` 目录，`scripts/smoke-test.sh`
会创建）。go-zero 的 logx 保持默认的 console writer。`docker-compose.yml` 仍
带着 Jaeger、Prometheus、Loki、Promtail，供填了 `RestConf` 的应用使用；本示例
按现状不会向它们导出任何数据，冒烟脚本也不再断言 `/metrics`。

## 运行

终端 A —— 启动 provider（常驻）：

```bash
go run ./provider
```

终端 B —— 启动 consumer（WS 拨号，一帧往返，自断言）：

```bash
go run ./consumer
```

consumer 预期输出：

```
Response from provider: Hello, go-zero!
```

或直接跑一次冒烟测试（起 provider、跑 consumer、然后收尾）：

```bash
bash scripts/smoke-test.sh
```

## 关于 `idl/gen-code.sh`

`idl/gen-code.sh` 是一个明确的 no-op —— 只是打印一条说明后退出。WebSocket 无法用
go-zero 的 `.api` DSL 表达，`goctl api go` 对路由和帧类型都无话可说。
可对比 `../greet-api/idl/gen-code.sh`（驱动 `goctl api go`）与 `../greet-rpc/idl/gen-code.sh`
（驱动 `goctl rpc protoc`）。要改 WS 字段或加路由，请直接编辑 `idl/greet.go`
与 `provider/handler.go`。
