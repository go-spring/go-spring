# starter-asynq/server

[English](README.md) | [中文](README_CN.md)

`starter-asynq/server` 是 Asynq starter 的入向（worker）半边：每个
`spring.asynq.server.<name>` 条目对应一个 `gs.Server` worker bean，从 Redis
消费任务并执行应用注册的 handler。生产者半边是
`go-spring.org/starter-asynq/client`，独立导入。

## 安装

```bash
go get go-spring.org/starter-asynq
```

## 快速开始

### 1. 导入

```go
import _ "go-spring.org/starter-asynq/server"
```

### 2. 配置

```properties
spring.asynq.server.a.addr=127.0.0.1:6379
spring.asynq.server.a.concurrency=4
```

### 3. 注入

```go
type Service struct {
    Server *StarterAsynqServer.Server `autowire:"asynq.server.a"`
}
```

### 4. 使用

```go
// 在 worker 启动前注册 handler。
s.Server.RegisterHandler("examples/basic/:greet", func(ctx context.Context, t *asynq.Task) error {
    return nil
})
```

## 核心特性

- **worker server** — 每个配置实例一个 `gs.Server`；跟随 gs 生命周期启动，启动后
  触发就绪信号，停止时排空。
- **优雅停机** — 停止时 `Server` 按 `shutdown-timeout` 排空在飞任务。
- **健康指示器** — `asynq-server:<name>` 探针用该实例连接选项新建客户端，发 Redis 自己的 `PING`。

## 高级特性

**多队列** — 按队列声明优先级权重：

```properties
spring.asynq.server.a.queues.critical=6
spring.asynq.server.a.queues.default=3
```

**多实例** — 追加 `spring.asynq.server.<name>` 条目即多个独立 worker。前缀即实现名，
每个条目都是一个实例并直接经 `conf.BindEach` 绑定：没有族级默认桶，也没有逐 key 回退，
条目自带全部所需配置。

## 设计说明

* **worker 是 `gs.Server`，不是 `gs.Runner`。** Go-Spring 的 `gs.Runner` 是启动期
  不可阻塞的接口；长驻消费者属于 `gs.Server`，worker 不阻塞启动且能优雅停止。它驱动
  asynq 的 `Start` + 等待 ctx，而非 `asynq.Server.Run`，后者自装的信号处理器会与
  Go-Spring 的关闭流程竞争。
* **worker 运行前随时可注册 handler。** `RegisterHandler` 可在构造之后调用（examples/basic/
  在自己的 `Init` 中调用）：mux 在首次使用时才创建，并与运行中的 server 共享。
* **panic 由 asynq 恢复，不是 starter。** asynq 的 processor guard 会恢复 handler panic；
  starter 刻意不再包第二层。
