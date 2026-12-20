# starter-lock-redis

[English](README.md) | [中文](README_CN.md)

`starter-lock-redis` 为 Go-Spring 应用贡献一个基于 Redis 的
[`lock.Locker`](../../cloud/lock) Bean，在已有的 Redis（single / sentinel /
cluster）上提供分布式锁与 Leader 选举，且不额外维护连接。

它属于 *Contributor* 形态（见 [starter/DESIGN.md](../DESIGN.md)）：
Starter 本身不占端口，也不持有自己的客户端；它复用 `starter-redigo` 已注册的
`*gredis.Client`，仅在 `lock.Locker` 这个与框架无关的接缝上贡献一个 Bean。
从 Redis 切换到 etcd/consul 只需要换一个 blank import，业务代码不动。

## 安装

```bash
go get go-spring.org/starter-lock-redis
```

## 快速开始

### 1. 同时引入两个 Starter

```go
import (
    _ "go-spring.org/starter-redigo"
    _ "go-spring.org/starter-lock-redis"
)
```

### 2. 先配置一个 Redis 客户端，再配置一个引用它的 Locker

```properties
# 由 starter-redigo 管理的 Redis 客户端。
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379

# 绑定到该客户端的 Locker，`client` 是 Redis 实例名。
spring.lock.jobs.backend=redis
spring.lock.jobs.client=cache
spring.lock.jobs.ttl=30s
spring.lock.jobs.key-prefix=myapp:
```

`client` 属性是**必填**的。启动时若缺失，Starter 会 fail-fast 直接拒绝启动，
不会静默 fallback 到某个默认实例。

### 3. 注入 `lock.Locker`

```go
import "go-spring.org/cloud/lock"

type Service struct {
    Lock lock.Locker `autowire:"jobs"`
}

func (s *Service) RunOnce(ctx context.Context) error {
    held, ok, err := s.Lock.TryAcquire(ctx, "nightly-report")
    if err != nil || !ok {
        return err
    }
    defer held.Unlock(ctx)
    // ...临界区...
    return nil
}
```

## 配置项

所有键都位于 `spring.lock.<name>` 下：

| 键               | 默认值   | 说明                                                                                     |
|------------------|----------|------------------------------------------------------------------------------------------|
| `client`         | —        | **必填。** 位于 `spring.redis.<client>` 下的 `*gredis.Client` Bean 名。                |
| `ttl`            | `30s`    | 默认租约 TTL。调用方可通过 `lock.WithTTL` 逐次覆盖。                                     |
| `renew-interval` | `0`      | 续租间隔。`0` 表示按 lock 包默认取 `ttl/3`；负值关闭自动续租。                            |
| `retry-interval` | `100ms`  | `Acquire` 在争抢中的轮询间隔。                                                           |
| `key-prefix`     | *空*     | 键名前缀，用于多个应用共享同一 Redis 时隔离命名空间。                                    |

## Leader 选举

在任意 `lock.Locker` 之上通过
[`lock.NewElection`](../../cloud/lock/election.go) 即可获得 Leader 选举能力：

```go
el := lock.NewElection(lock.ElectionConfig{
    Locker: s.Lock,
    Key:    "scheduler-leader",
    OnStartedLeading: func(ctx context.Context) {
        // 只有 Leader 才会执行的工作；ctx 取消时尽快返回。
    },
})
go el.Run(ctx)
```

由于 Election 是构建在 `Locker` 接口之上的，同一段代码在 Redis、etcd、consul、
或内置的 in-memory 实现上表现一致。

## 保证

* **争抢下的正确性** —— 使用 Redis `SET NX PX` 抢锁；释放走 Lua 的
  compare-and-DEL，租约过期的旧持有者不会误删他人的锁。
* **幂等 `Unlock`** —— 第二次及以后调用是空操作；只有当 Redis 明确证明键
  已被其他 token 持有时，才返回 `lock.ErrNotHeld`。
* **丢失信号** —— 续租循环一旦发现键消失或被他人接管，就关闭 handle 的
  `Lost()` channel，临界区可以据此尽快中止。
* **fail-fast 配置** —— 缺少 `client` 直接启动失败，而不是等到第一次
  `Acquire` 才暴露问题。

## 单 Redis Redlock

本 Starter 实现的是单节点 Redlock。多节点 Redlock 未内置：Sentinel 故障切换
或 Cluster HA 已能覆盖常见场景，如需更强一致性，请换到 etcd 或 consul 版本
（同样是 blank import 切换，代码不动）。

## 日志 tag

`cloud/lock` 的运行期日志使用 tag `_app_lock_access`（lock 访问日志——每次 acquire、
try_acquire、unlock，以及持锁期间发生的丢锁）。如需与主日志分开单独调整，可为该 tag 绑定
独立的 logger：

```properties
logger.lock_access.type=Logger
logger.lock_access.level=WARN
logger.lock_access.tag=_app_lock_access
```

## 测试

```bash
go test ./...              # 单测：observe 包装契约，不需要 Redis
cd examples/basic/wiring_test.go && ./check.sh   # 对真实 Redis 运行自校验 examples/basic/wiring_test.go
```

单测覆盖带观测的 locker 契约（bean 是包裹后端的 `lock.ObservedLocker`）。
所有需要真实服务的行为都由自校验的 [examples/basic/wiring_test.go/](examples/basic/wiring_test.go) 证明：锁竞争、key 前缀隔离、
幂等 `Unlock`、接管后的 token fencing、超过 TTL 的自动续租、键消失时 `Lost()` 触发、
阻塞 `Acquire`、以及并发 `TryAcquire` 的唯一赢家。不再有 `go test -tags integration` 测试集。

## 设计说明

* **`*gredis.Client` 是借用的，从不拥有。** 本 starter 复用 `client=` 指名的 bean，且从不关闭它——其 destroy 钩子只停掉自己启动的后台续期 goroutine。连接的生命周期归 `starter-redigo`。
* **没有 `driver=` 键：后端由空导入决定。** `cloud/lock` 需要的是一个**活的**后端句柄，而非声明式的 driver 字符串，因此与 `cloud/discovery` / `cloud/governance/dataplane/outbound/resilience` 不同，它没有包级 driver 注册表；切换到 etcd/consul/k8s 只是在同一个 `spring.lock` 前缀下换一行空导入。
* **逐次获取的旋钮走 `lock.Option`，而非配置。** TTL、续租/重试间隔与 fencing token 都是逐次调用的选项；配置只提供默认值，因此各后端的调参方式完全一致。
* **一个 `Locker` 绑定恰好一个 Redis 实例。** `client=` 显式且必填——不做自动探测——因此两个 Redis 实例就是两个客户端 bean 加两个锁实例。
