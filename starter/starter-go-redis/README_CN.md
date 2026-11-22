# starter-go-redis

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

`starter-go-redis` 提供了基于 go-redis 的 Redis 客户端封装，
方便在 Go-Spring 服务中快速集成和使用 Redis。

## 安装

```bash
go get go-spring.org/starter-go-redis
```

## 快速开始

### 1. 引入 `starter-go-redis` 包

参见 [main.go](example/main.go) 文件。

```go
import _ "go-spring.org/starter-go-redis"
```

### 2. 配置 Redis 实例

在项目的[配置文件](example/conf/app.properties)中添加 Redis 配置，比如：

```properties
spring.go-redis.instances.main.addr=127.0.0.1:6379
```

### 3. 注入 Redis 实例

参见 [main.go](example/main.go) 文件。

```go
import "github.com/redis/go-redis/v9"

type Service struct {
    Redis *StarterGoRedis.Client `autowire:"main"` // 包装 redis.UniversalClient
}
```

### 4. 使用 Redis 实例

参见 [main.go](example/main.go) 文件。

```go
str, err := s.Redis.Get(r.Context(), "key").Result()
str, err := s.Redis.Set(r.Context(), "key", "value", 0).Result()
```

## 拓扑（单机 / 哨兵 / 集群）

一期仅支持单机拓扑：每个实例拨一个 `addr`（或通过服务发现解析 `service-name`）。

### single（默认）

通过 `addr`（或服务发现的 `service-name`）连接单个节点，bean 类型为 `*StarterGoRedis.Client`。

```properties
spring.go-redis.instances.cache.addr=127.0.0.1:6379
# 或通过服务发现解析地址：
# spring.go-redis.instances.cache.service-name=redis-main
```

TLS、连接池大小、超时、OTel 连接池指标以及启动期 fail-fast `HealthCheck` 均生效。信号由家族执行链发射——每条命令的
span、call 级与 attempt 级时延直方图，以及 tag 为 `_app_redis_access` 的访问日志。

本地拉起依赖参见 [docker-compose.yml](example/docker-compose.yml)。

## 兼容性

Dragonfly 与 Kvrocks 说 Redis 线协议，因此本 starter 可直接驱动它们——把
`addr` 指向 Dragonfly/Kvrocks 端点即可。RESP 协议内的特性共享；协议之外的
特性（Dragonfly 多租户、Kvrocks 命名空间）不在范围内，需自定义 driver。

## 核心功能

[main.go](example/main.go) 示例程序演示并断言了三项 Redis 核心操作：

* **字符串 SET/GET**：通过 `Set(...)` 写入值，再通过 `Get(...)` 读回。
* **INCR 计数器**：先通过 `Del(...)` 复位，再使用 `Incr(...)` 原子自增。
* **EXPIRE + TTL**：使用 `Expire(...)` 为 key 设置过期时间，并通过 `TTL(...)` 查询剩余存活时间。

## 高级功能

* **支持多 Redis 实例**：可以在配置文件中定义多个 Redis 实例，并在项目中使用 name 进行引用。

  bean `*StarterGoRedis.Client`；其内嵌的底层客户端为 `*redis.Client`（单机/哨兵）或 `*redis.ClusterClient`（集群）。
* **支持 Redis 扩展**：可以通过实现 `Driver` 接口来扩展 Redis 功能。`CreateClient` 返回包装体
  `*StarterGoRedis.Client`，用 `NewClient` 构建；集群支持是可选的 `ClusterDriver` 接口，因此只构建单机/哨兵客户端的
  Driver 仍然有效。当容器中存在多个 Driver bean 时，实例可
  按名指定：`spring.go-redis.instances.<name>.driver = <bean 名>`（留空 = 先回退家族级 `spring.<family>.default.driver`，再按类型注入唯一 Driver bean；指定的 bean 不存在则启动失败）。
* **启动期连接校验（可选）**：设 `ping=true` 后，创建客户端时会执行一次 `HealthCheck`（即 `Ping`），地址配置错误或服务不可达时启动即失败，而非等到首次请求。默认关闭：尚未就绪的后端不应阻塞启动。
* **健康检查 / readiness**：`HealthCheck(ctx, client)` 是就绪探针——自动装配的 `health.Indicator` 即委托于它，也可直接在注入的客户端上调用。
* **连接池运行时监控**：`client.PoolStats()` 返回连接池实时计数（命中、未命中、总连接/空闲连接）。
* **TLS**：开启 `tls.enabled` 并提供 `ca-file`（双向 TLS 再加 `cert-file`/`key-file`）即可通过 TLS 连接 Redis，
  详见 [app.properties](example/conf/app.properties) 中的注释示例。
* **分布式缓存后端**：`AsCache(client, codec)` 将客户端适配为 `cloud/cache.Cache`,作为多级缓存的共享(远端)层。
  值用 codec 序列化(传 nil 默认 JSON)。
* **分布式限流计数器**：`NewClusterLimiter(client)` 返回基于原子 Lua 令牌桶的
  `ratelimit.Limiter`。把它贡献成 bean，driver 构建的每个 executor 都花它，
  同一 scope 的一份预算即跨副本共享——不贡献时每个 executor 各自持有私有预算。
