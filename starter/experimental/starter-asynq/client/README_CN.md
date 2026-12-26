# starter-asynq/client

[English](README.md) | [中文](README_CN.md)

`starter-asynq/client` 是 Asynq starter 的出向（生产者）半边：每个
`spring.asynq.client.<name>` 条目对应一个入队 `Client` bean。worker 半边是
`go-spring.org/starter-asynq/server`，独立导入。

## 安装

```bash
go get go-spring.org/starter-asynq
```

## 快速开始

### 1. 导入

```go
import _ "go-spring.org/starter-asynq/client"
```

### 2. 配置

```properties
spring.asynq.client.a.addr=127.0.0.1:6379
spring.asynq.client.a.db=0
```

### 3. 注入

```go
type Service struct {
    Client *StarterAsynqClient.Client `autowire:"a"`
}
```

### 4. 使用

```go
_, err := s.Client.Enqueue(ctx, asynq.NewTask("examples/basic/:greet", payload), asynq.Queue("default"))
```

## 核心特性

- **入队经过治理** — 构造函数接收必填的 `*outbound.Runtime`，为
  `asynq:<addr>` 服务标签构建 executor。`Client.Enqueue` 在该 executor 下运行：
  限流、熔断、超时与重试按推送的治理规则生效，observe 包装层同时发射
  span、指标与访问日志。
- **健康指示器** — `asynq-client:<name>` 探针用该实例连接选项新建客户端，发 Redis 自己的 `PING`。

## 高级特性

**多实例** — 追加 `spring.asynq.client.<name>` 条目即多个独立生产者。前缀即实现名，
每个条目都是一个实例并直接经 `conf.BindEach` 绑定：没有族级默认桶，也没有逐 key 回退，
条目自带全部所需配置。

## 可观测

starter **声明**每次入队是什么（`client.go`）：span 名 `enqueue`，
`messaging.system`/`messaging.operation` 标签，任务类型作为
`messaging.destination.name` 的 span/日志明细。信号由 executor 的 observe 包装层发射——
调用路径上唯一能看到整次调用（含重试）的点——所以除调用级
`messaging.client.operation.duration` 直方图外，每次调用还上报尝试级
`messaging.client.attempt.duration`，以及 `messaging.client.active_requests` gauge、
`resilience.client.calls` 计数器和带 `_app_asynq_access` 标签的访问日志。未导入
`starter-otel` 安装 provider 时全部为空操作。

## 设计说明

* **包装体的 `Enqueue` 才走治理路径。** 内嵌的 `*asynq.Client` 会把上游所有入队方法
  原样提升，那些方法会绕过 executor，应调用 `Client.Enqueue`。
* **payload 是你自己的 `[]byte`。** 序列化、重试/队列策略（asynq `Options` 原样透传）
  与 cron 调度都属于 asynq 本身——通过 asynq API 配置，不走 starter 配置。
* **自定义 `Driver` 只替换 client 方向的连接组装**；治理仍在上一层，即 publisher bean。
