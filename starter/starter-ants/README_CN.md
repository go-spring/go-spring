# starter-ants

[English](README.md) | [中文](README_CN.md)

`starter-ants` 基于 [ants](https://github.com/panjf2000/ants) 提供了进程内协程池封装，
让你在 Go-Spring 应用中轻松集成并使用高性能、资源可控的协程池。

完整配置参考、装配时序与排障指南见 [USAGE_CN.md](USAGE_CN.md)。

## 安装

```bash
go get go-spring.org/starter-ants
```

## 快速开始

### 1. 引入 `starter-ants` 包

参考 [main.go](examples/basic/main.go) 文件。

```go
import _ "go-spring.org/starter-ants"
```

### 2. 配置 ants 协程池

在项目的[配置文件](examples/basic/conf/app.properties)中添加 ants 配置，例如：

```properties
spring.ants.main.size=256
```

### 3. 注入 ants 协程池

参考 [main.go](examples/basic/main.go) 文件。

```go
import (
    _ "go-spring.org/starter-ants" // registers the pool beans
    "go-spring.org/cloud/gopool"
)

type Service struct {
    Pool *gopool.Pool `autowire:"main"`
}
```

### 4. 使用 ants 协程池

参考 [main.go](examples/basic/main.go) 文件。

```go
// Submit 对齐 goutil.Go：任务收到 ctx，返回的句柄取代调用方自己的 WaitGroup。
h, err := s.Pool.Submit(ctx, func(ctx context.Context) {
    // 在池化协程上执行任务
}, goutil.DetachCancel)

// 有返回值的任务用 SubmitValue（对应 goutil.GoValue）。
f, err := s.Pool.SubmitValue(ctx, func(ctx context.Context) (string, error) {
    return "done", nil
}, goutil.DetachCancel)
v, err := f.Wait()
```

## 核心特性

[main.go](examples/basic/main.go) 程序演示并断言了核心能力：

* **Submit** —— 把任务分发到池化协程上执行，并通过句柄等待全部完成。
* **实例隔离** —— 两个命名池彼此完全独立，由各自配置的容量证明。
* **非阻塞过载** —— 配置为非阻塞的池在满载时，`Submit` 返回 `gopool.ErrPoolOverload` 而非阻塞等待。
* **句柄式 Submit** —— `Submit(ctx, f, mode) (*goutil.Status, error)` 对齐 `goutil.Go`：任务拿到 `ctx`，调用方拿到完成句柄；`SubmitValue` 对应 `goutil.GoValue`
* **panic 处理** —— 提交任务的 panic 由同一套 `goutil` 机制 recover 并经共享链上报，不崩溃 worker。

## 高级特性

* **支持多个命名池**：`spring.ants` 前缀即实现名，因此 `spring.ants.<name>` 下每个条目
  都会注册为一个具名 `*gopool.Pool` bean，没有 `backend` 判别字段。
* **可插拔 `Driver` bean**：提供具名的 `StarterAnts.Driver` bean 并通过
  `spring.ants.<name>.driver` 按池选择，即可自定义建池逻辑。内置 `DefaultDriver`
  无条件注册，因此 `driver` 留空仅在它是唯一 `Driver` bean 时成立。Driver 返回的是包着自家后端的
  族类型 `*gopool.Pool`：任务语义和指标归族类型，自定义 Driver 跳不掉。
* **内置 OTel 指标（`Observer`）**：默认通过 `NewOTelObserver()`（`gs.OnMissingBean[Observer]()`）
  上报 `ants.submit.total{instance,status}` 以及各池的实时 gauge
  （`ants.pool.cap`、`ants.pool.running`、`ants.pool.free`、`ants.pool.waiting`），
  提供自定义 `Observer` bean 即可替换。
* **干净关闭**：停机时 destroy 回调调用 `Release()`，停止 purge goroutine、回收所有 worker；默认的 OTel observer（bean `ants.observer`，导出为 `Observer` 与 `gs.PreStopper`）在 `PreStop` 中统一注销各池的 gauge 回调。
