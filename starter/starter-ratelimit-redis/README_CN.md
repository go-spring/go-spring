# starter-ratelimit-redis

Go-Spring 限流阶段的 Redis 计数器后端：贡献一份
[`ratelimit.Provider`](../../cloud/governance/capability/ratelimit/factory.go) 计数器存储，
其令牌桶状态放在 Redis 里，于是服务多副本（replica）共享每个 scope 的同一个预算，
而不是每个副本各自计数。

## 功能

- 只贡献一个名为 `redis`、导出算法 `redis:token-bucket` 的 `ratelimit.Provider` bean（具体类型
  `*gredis.RateLimitProvider`，经 `.As[ratelimit.Provider]()` 注册），建立在
  [`spring.redis-ratelimit.client`](#配置方式) 所指名的 `*gredis.Client` bean 之上。
- 规则通过点名算法来选择本存储：`limiter: redis:token-bucket`。容器里没有导出该名字的 provider 时，
  文档在 apply 时被拒绝；贡献本 provider 让这个名字可用，解析到该规则的每个 executor 都去花这个
  共享存储。共享的是计数器而不是 executor（每个服务标签各有自己的 executor）——共享存储加宽的只是
  一份预算能扩多宽，覆盖范围不变。
- 计数本身（单条 Lua `EVAL`/`EVALSHA` 原子完成补充+扣减、桶状态存 hash、key 带 TTL 防冷键堆积、
  超限拒答本地缓存 10ms 吸收风暴）就是 `cloud/redis` 家族实现；本 starter 只决定计数器放在哪里。
- executor/熔断/重试逻辑原封不动：超限请求是拒绝还是排队仍由 executor 决定。所以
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
（`rate-limit`、`burst`、`limiter`、`window`、`max-wait`、`warm-up`、`cold-factor`、`deny-on-failure`）是治理规则文档上的
[`ratelimit.Policy`](../../cloud/governance/capability/ratelimit/policy.go) 字段，不是 starter 配置。

## 使用方式

调用点无需任何接线：已经在限流的东西——各客户端 starter 的 executor、gateway 的 `rateLimit`
过滤器——在 starter 配置好后自动花这份存储。

```properties
# 过滤器只写预算，不指定存储：本 starter 跑起来后，预算是
# 所有 gateway 副本共享的。
spring.gateway.routes.api.filters=rateLimit(rate=100)
```

自己构造 policy 的应用代码走同一个权威：

```go
exec := runtime.ExecutorFor("ratelimit-redis", "ratelimit-redis:api", nil, resilience.TimeoutRetry{})
op := chain.Operation{Request: chain.Request{Action: "serve"}}
err := exec.Execute(ctx, op, new(chain.Recorder), func(context.Context, *chain.Round) error { return nil })
// errors.Is(err, chain.ErrRateLimited) → 429
```

## 边界

- 只支持令牌桶。provider 通过 `ratelimit.Provider.Algorithms()` 只导出 `redis:token-bucket`，
  所以其他算法名（如 `sliding-window`、`fixed-window`）会在文档 apply 时被拒绝，而不是被悄悄按
  令牌桶计数。共享预算的正确性来自那条原子脚本，而窗口无法廉价地套进一条脚本。
- 不提供排队与预热：`Provider.Validate` 在文档 apply 时拒绝 `max-wait > 0` 与 `warm-up > 0`；
  超限请求立即以 `chain.ErrRateLimited` 拒绝。等一个令牌意味着轮询 Redis；排队留给内存存储。
- Redis 故障默认不拦住调用：executor 记录计数器存储失败（Warn）后放行；规则设
  `deny-on-failure=true` 可改为拒绝调用（fail-closed）。
- 时钟：补充计算在 Redis 内部用调用方传入的 `now`（毫秒精度），副本间时钟偏移会直接影响
  公平性。

## 测试

`go test ./...` 是纯单测：装配契约（配置后贡献导出 `redis:token-bucket` 算法的 provider，未配置不贡献，
client 为空则启动失败，provider 与 redis client 的 Lazy 槽解开构造环），
以及在 `cloud/redis` 里对"我们发给 Redis 的东西"的断言（针对 `ratelimit:<scope>` key 的 EVALSHA、
策略的 rate/burst/请求数、NOSCRIPT 时回退 EVAL、空预算时完全不碰 Redis、超限拒绝的本地缓存、
不自我限流）。只有 Redis 能回答的——跨副本共享预算、批量原子性、TTL 到期、并发下的放行数——由
[examples/basic/](examples/basic/) 的 docker 冒烟脚本（`examples/basic/check.sh`）负责：两个"副本"
打真实 Redis，自断言预算与补充恢复。

## 设计说明

* **它插的是计数器接缝，不是执行引擎接缝。** 限流阶段通过 `ratelimit.Provider` 贡献不同算法/存储，
  `ratelimit.Factory` 按算法名收集所有 provider；本 starter 只提供共享存储这一种 provider，executor 的
  熔断/重试/超时逻辑不受影响。
* **计数逻辑不在这里实现。** 那条原子 Lua 令牌桶住在 `cloud/redis` 家族包里；本 starter 只决定计数器放在哪——
  任何 redis starter 发布的家族 client bean 都能用。计数流量走客户端的完整治理路径，并通过上下文标记
  排除自我限流。
* **key 形如 `ratelimit:<scope>`，落在同一个 Redis 里。** 不同 scope 各自独立预算，因此 scope 名就是隔离机制。
