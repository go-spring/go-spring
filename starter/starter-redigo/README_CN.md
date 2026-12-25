# starter-redigo

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

`starter-redigo` 提供了基于 redigo 的 Redis 客户端封装，
方便在 Go-Spring 服务中快速集成和使用 Redis。

## 安装

```bash
go get go-spring.org/starter-redigo
```

## 快速开始

### 1. 引入 `starter-redigo` 包

参见 [main.go](examples/load/wiring_test.go/main.go) 文件。

```go
import _ "go-spring.org/starter-redigo"
```

### 2. 配置 Redis 实例

在项目的[配置文件](examples/load/wiring_test.go/conf/app.properties)中添加 Redis 配置，比如：

```properties
spring.redis.main.backend=redigo
spring.redis.main.addr=127.0.0.1:6379
```

### 3. 注入 Redis 实例

参见 [main.go](examples/load/wiring_test.go/main.go) 文件。

```go
import "github.com/gomodule/redigo/redis"

type Service struct {
    Redis *StarterRedigo.Pool `autowire:"main"`
}
```

### 4. 使用 Redis 实例

参见 [main.go](examples/load/wiring_test.go/main.go) 文件。

```go
c := s.Redis.Get() // 从池里借连接
defer c.Close()
str, err := redis.String(c.Do("GET", "key"))
_, err = c.Do("SET", "key", "value")
```

## 核心功能

[main.go](examples/load/wiring_test.go/main.go) 文件演示了以下核心 Redis 功能：

* **字符串 SET/GET**：使用 `SET` 存储字符串值，使用 `GET` 读取。
* **INCR 计数器**：使用 `INCR` 对整型计数器进行原子自增。
* **EXPIRE + TTL**：使用 `EXPIRE` 为键设置过期时间，使用 `TTL` 查询剩余存活时间。

## 高级功能

* **支持多 Redis 实例**：可以在配置文件中定义多个 Redis 实例，并在项目中使用 name 进行引用。
* **支持 Redis 扩展**：可以通过实现 `Driver` 接口来扩展 Redis 功能，参见示例中的 `AnotherRedisDriver` 实现。
* **启动期连接校验（fail-fast）**：创建连接池后会执行 `HealthCheck`（拨一条裸连接执行 `PING`），地址配置错误或服务不可达时启动即失败，而非等到首次请求。
* **服务发现**：配置 `service-name`（并用 `discovery` 指定已注册的后端，无默认后端）替代 `addr`；`Resolver` 通过注册的
  `discovery.Discovery` 后端解析服务，并在连接池每次新建连接时拨向一个存活实例。配合 `conn-max-lifetime`，池内连接会平滑
  切换到更新后的地址而无需重建连接池。关闭时 starter 会停止后台 watch。后端示例参见
  [discovery.go](examples/load/wiring_test.go/discovery.go)。
* **健康检查 / readiness**：`HealthCheck(ctx, pool)` 拨一条裸连接执行 `PING`；自动装配的 `health.Indicator` 即委托于它。
* **连接池运行时监控**：`pool.Stats()` 返回连接池实时计数（活跃/空闲连接）。
* **TLS**：开启 `tls.enabled` 并提供 `ca-file`（双向 TLS 再加 `cert-file`/`key-file`）即可通过 TLS 连接 Redis。
  TLS 字段布局与家族契约一致。

## 可观测

redigo 没有官方的 OpenTelemetry 埋点。本 starter 因此自带模块内观测层：只声明每条命令是什么（`observe.go`）：span 名、`db.system`/`db.operation` 标签，以及作为
`db.statement` span/日志细节的命令摘要。信号本身由 resilience 层发射——它是命令链条上唯一看得见整次调用（含重试）
的点——所以除 call 级 `db.client.operation.duration` 直方图外，每次调用还多一条 attempt 级的
`db.client.attempt.duration` 直方图，以及 tag 为 `_app_redigo_access` 的访问日志。未导入 starter-otel 时全部为空操作。

> 本 starter 是本仓库唯一的 Redis driver。早期版本的 `starter-go-redis` 已移除：它的单地址池模型无法表达框架的逐轮寻址与集中池控制，且从 go-redis v9.17 起其拨号路径会替换调用方 context。完整原因见 [GUIDE §14](GUIDE.md#十四为什么只保留-redigo-driver)。
