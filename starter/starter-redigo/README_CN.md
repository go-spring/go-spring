# starter-redigo

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

`starter-redigo` 基于 [redigo](https://github.com/gomodule/redigo) 提供 Go-Spring 的 Redis 客户端。
每个声明了 `backend=redigo` 的 `spring.redis.<name>` 条目注册一个名为 `<name>` 的
`*gredis.Client` bean（`go-spring.org/cloud/redis` 家族客户端），并附带一个
`cache.Cache` bean `redigo:<name>`，以及（`health` 默认 `true`）一个名为
`redigo:<name>` 的 `health.Indicator` bean。

## 安装

```bash
go get go-spring.org/starter-redigo
```

## 快速开始

### 1. 引入 `starter-redigo` 包

参见 [main.go](examples/basic/main.go) 文件。

```go
import _ "go-spring.org/starter-redigo"
```

### 2. 配置 Redis 实例

在项目的[配置文件](examples/basic/conf/app.properties)中添加 Redis 配置，比如：

```properties
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379
```

### 3. 注入 Redis 实例

参见 [main.go](examples/basic/main.go) 文件。

```go
import gredis "go-spring.org/cloud/redis"

type Service struct {
    Redis *gredis.Client `autowire:"cache"`
}
```

### 4. 使用 Redis 实例

参见 [main.go](examples/basic/main.go) 文件。

```go
_, err := s.Redis.Set(ctx, "key", "value").Result()
v, err := s.Redis.Get(ctx, "key").Result()
```

## 核心功能

[main.go](examples/basic/main.go) 文件演示了以下核心 Redis 功能：

* **字符串 SET/GET**：使用 `SET` 存储字符串值，使用 `GET` 读取。
* **INCR 计数器**：使用 `INCR` 对整型计数器进行原子自增。
* **EXPIRE + TTL**：使用 `EXPIRE` 为键设置过期时间，使用 `TTL` 查询剩余存活时间。
* **分块 pipeline**：`max-batch-size=2` 时，5 条 SET 分成 2+2+1 次写，调用方仍看到一次调用。

## 高级功能

* **支持多 Redis 实例**：可以在配置文件中定义多个 Redis 实例，并在项目中使用 name 进行引用。
* **支持 Redis 扩展**：可以通过实现 `Driver` 接口来扩展 Redis 装配，参见示例中的 `AnotherRedisDriver` 实现。
* **启动期连接探测（opt-in）**：设置 `ping=true` 时，创建连接池后调用 `Client.Probe`（拨一条连接执行一次
  `PING`）做启动检查；`Probe` 自带 1 秒预算并旁路治理执行器，紧的限流或打开的熔断不会拦截启动探测。
  默认 `false`：redigo 连接池惰性拨号，地址配置错误或服务不可达时在首条命令才暴露。
* **服务发现**：配置 `service-name`（并用 `discovery` 指定已注册的发现后端，无家族级默认后端）替代 `addr`；
  `outbound.Runtime.DiscoveryChain` 解析服务，并把受治理的 `loadbalance` 链注册到实例标签下。命令**每轮**
  寻址时选端点——重试会重选并排除本次调用已失败的端点。配合 `pool.max-lifetime`，池内连接会平滑切换到
  更新后的地址而无需重建连接池。关闭时释放该链；新鲜度由发现后端维护，没有每池的后台 watch。
  后端示例参见 [discovery.go](examples/discovery/discovery.go)。
* **健康检查 / readiness**：`health` 默认 `true`，注册名为 `redigo:<name>` 的 `health.Indicator`，其探针是
  `Client.Probe`（一次 PING，1 秒预算，旁路治理执行器）。设 `health=false` 不注册指示器。
* **连接池运行时监控**：`Client.Stats()` 返回 `connpool.PoolStats`（Active/Idle/Endpoints、连接上限，以及
  累计的 Hit/Dialed/Exhausted/DialFailed）。
* **TLS**：开启 `tls.enabled` 并提供 `tls.ca-file`（双向 TLS 再加 `tls.cert-file`/`tls.key-file`）即可通过 TLS 连接
  Redis；`tls.server-name` 与 `tls.insecure-skip-verify` 按共享 `tls` 块语义生效。

## 可观测

redigo 没有官方的 OpenTelemetry 埋点。命令的语义身份在家族客户端 `cloud/redis` 中声明：span 名与
`db.system`/`db.operation` 标签，以及作为 `db.statement` span/日志细节的命令摘要（命令 + 首个参数，截断到
512 字节）。信号本身由 resilience 层发射——它是命令链条上唯一看得见整次调用（含重试）的点——所以除
call 级 `db.client.operation.duration` 直方图外，每次调用还多一条 attempt 级的
`db.client.attempt.duration` 直方图，以及 tag 为 `_app_redis_access` 的访问日志；连接池计数经共享的
`connpool.*` 指标上报，标签 `pool="redigo:<service-name 或 addr>"`。未导入 starter-otel 时全部为空操作。

> 本 starter 是本仓库唯一的 Redis driver。早期版本的 `starter-go-redis` 已移除：它的单地址池模型无法表达框架的逐轮寻址与集中池控制，且从 go-redis v9.17 起其拨号路径会替换调用方 context。完整原因见 [GUIDE](GUIDE.md#为什么只保留-redigo-driver)。
