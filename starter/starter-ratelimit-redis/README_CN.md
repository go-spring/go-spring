# starter-ratelimit-redis

Go-Spring 限流阶段的 Redis 计数器后端：贡献一份
[`ratelimit.Provider`](../../../cloud/governance/dataplane/outbound/resilience/ratelimit.go) 计数器存储，
其令牌桶状态放在 Redis 里，于是服务多副本（replica）共享每个 scope 的同一个预算，
而不是每个副本各自计数。

## 功能

- 只贡献一个名为 `redis`、导出算法 `redis:token-bucket` 的 `ratelimit.Provider` bean，建立在
  [`spring.redis-ratelimit.client`](#配置方式) 所指名的 `*gredis.Client` bean 之上。
- 规则通过点名算法来选择本存储：`limiter: redis:token-bucket`。容器里没有导出该名字的 provider 时，
  文档在 apply 时被拒绝；贡献本 provider 让这个名字可用，解析到该规则的每个 executor 都去花这个
  共享存储。共享的是计数器而不是 executor（manager 为每个调用方各建一个）——共享存储加宽的只是
  一份预算能扩多宽，覆盖范围不变。
- 计数本身（单条 Lua `EVAL` 原子完成补充+扣减、桶状态存 hash、key 带 TTL 防冷键堆积）就是
  `cloud/redis` 家族实现；本 starter 只决定计数器放在哪里。
- executor/熔断/重试 driver 原封不动：超限请求是拒绝还是排队仍由 executor 决定。所以
  跨副本限流就是"跑起本 starter 并在规则里点名 `redis:token-bucket`"，既没有按路由的开关，
  也没有按客户端的开关。

## 配置方式

```properties
# redis 客户端（starter-redigo）
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379

# 指名提供共享计数器的 *gredis.Client bean。必填——值为空即装配失败。
spring.redis-ratelimit.client=cache
```

配置块存在即打开本 starter；只 import 未配置则什么都不贡献，每个 executor 保持自己的私有预算。限流参数
（`rate-limit`、`burst`、`limiter`、`window`、`rate-limit-max-wait`）是治理规则文档上的
[`resilience.Policy`](../../../cloud/governance/dataplane/outbound/resilience/policy.go) 字段，不是 starter 配置。

## 使用方式

调用点无需任何接线：已经在限流的东西——各客户端 starter 的 executor、gateway 的 `rateLimit`
过滤器——在 starter 配置好后自动花这份存储。

```properties
# 过滤器只写预算，不写 driver：本 starter 跑起来后，预算是
# 所有 gateway 副本共享的。
spring.gateway.route.api.filters=rateLimit(rate=100)
```

自己构造 policy 的应用代码走同一个权威：

```go
exec := mgr.ExecutorFor("ratelimit-redis", "ratelimit-redis:api")
err := exec.Execute(ctx, chain.Operation{}, func(context.Context) error { return nil })
// errors.Is(err, resilience.ErrRateLimited) → 429
```

## 边界

- 只支持令牌桶。store 通过 `ratelimit.AlgorithmLimiter` 声明这一点，所以 `sliding-window`
  规则会在文档 apply 时被拒绝，而不是被悄悄按令牌桶计数。共享预算的正确性来自那条原子脚本，
  而窗口无法廉价地套进一条脚本。
- 不提供排队：`resilience.Policy.RateLimitMaxWait` 被忽略，超限请求立即以 `ErrRateLimited`
  拒绝。等一个令牌意味着轮询 Redis；排队留给内存存储。
- Redis 故障不会拦住调用：executor 记录计数器存储失败后放行。
- 时钟：补充计算在 Redis 内部用调用方传入的 `now`（毫秒精度），副本间时钟偏移会直接影响
  公平性。

## 测试

`go test ./...` 是纯单测：装配契约（配置后贡献导出 `redis:token-bucket` 算法的 provider，未配置不贡献，client 为空则启动失败），
以及在 `cloud/redis` 里对"我们发给 Redis 的东西"的断言（针对 `ratelimit:<scope>` key 的 EVALSHA、
策略的 rate/burst/请求数、NOSCRIPT 时回退 EVAL、空预算时完全不碰 Redis）。只有 Redis 能回答的——
跨副本共享预算、批量原子性、TTL 到期、并发下的放行数——由 [examples/basic/wiring_test.go](examples/basic/wiring_test.go) 的 docker 冒烟脚本
（`examples/basic/wiring_test.go/check.sh`）负责：两个"副本"打真实 Redis，自断言预算与补充恢复。

## 设计说明

* **它插的是计数器接缝，不是 driver 接缝。** `resilience` 有两条接缝：`Driver` 决定*用哪个引擎*执行 policy（一个把限流 + 熔断 + 重试 + 超时打包的 Executor），`Limiter` 决定*计数器放在哪里*。从 `Driver` 去接 Redis 会把熔断与重试一并拖离 `default`/`sentinel`，因此分布式限流走 `Limiter`，与进程内熔断保持正交。
* **计数逻辑不在这里实现。** 那条原子 Lua 令牌桶住在 `cloud/redis` 家族包里；本 starter 只决定计数器放在哪——任何 redis starter 发布的家族 client bean 都能用。
* **key 形如 `ratelimit:<scope>`，落在同一个 Redis 里。** 不同 scope 各自独立预算，因此 scope 名就是隔离机制；`n > 1` 的请求在单条脚本内全有或全无。
