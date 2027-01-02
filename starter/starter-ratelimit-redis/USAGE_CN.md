# starter-ratelimit-redis 使用说明 — 参考手册

[English](USAGE.md) | [中文](USAGE_CN.md)

详尽使用参考。概览见 [README_CN.md](README_CN.md)。下文所有行为声明均对照当前源码
（`starter.go`、`config.go`）、`cloud/redis` 家族令牌桶计数器实现（`ratelimit.go`）、
[`ratelimit` capability](../../cloud/governance/capability/ratelimit/factory.go) 的
`Provider` 收集机制，以及自校验的 [examples/basic/](examples/basic/)（`examples/basic/check.sh`）。
限流语义本身记在 `cloud/governance/capability/ratelimit` 与
`cloud/governance/dataplane/outbound/resilience`——本文只写本 starter 的增量。

**激活方式**：任一 `spring.redis-ratelimit.*` 键即武装 starter 的 module。`redis-ratelimit`
这个名字同时表达了能力（限流）和实现（Redis），并固定了进程级单实例语义。
`spring.redis-ratelimit.client` 指名的 `*gredis.Client` bean（由 starter-redigo 在
`spring.redis.<client>` 下提供）所连的 Redis 实例承载计数器。starter 贡献一个名为 `redis`、
具体类型为 `*gredis.RateLimitProvider`、导出算法 `redis:token-bucket` 的 `ratelimit.Provider`
bean（经 `.As[ratelimit.Provider]()` 注册）。规则通过点名该算法来选择它
（`limiter: redis:token-bucket`）；容器里没有导出该名字的 provider 时，文档在 apply 时被拒绝。
一旦被选中，进程内每个 executor 都花 Redis 里每个 scope 的同一个预算——而且是跨副本的，
这是 executor 本地预算做不到的。

---

## 1. 完整工程示例

两个 HTTP"副本"共享 Redis 中的一个全局令牌预算——跨副本限流的演练场。文件树（即仓内示例）：

```
demo/
├── go.mod
├── main.go
├── server.go
├── source.go
└── conf/
    ├── app.properties
    └── ratelimit.properties
```

**go.mod**（关键依赖）：

```
require (
    go-spring.org/cloud                   latest
    go-spring.org/spring                  v1.3.x
    go-spring.org/starter-http            latest
    go-spring.org/starter-redigo          latest
    go-spring.org/starter-ratelimit-redis latest
)
```

**main.go** —— 预算来自治理规则里的 `ratelimit.Policy`，调用走 executor：

```go
package main

import (
    "context"
    "errors"
    "net/http"

    "go-spring.org/cloud/governance/dataplane/outbound"
    "go-spring.org/cloud/governance/dataplane/outbound/chain"
    "go-spring.org/cloud/governance/dataplane/outbound/resilience"
    "go-spring.org/cloud/smoke"
    "go-spring.org/spring/gs"
    StarterHTTPServer "go-spring.org/starter-http/server"
    _ "go-spring.org/starter-ratelimit-redis"
    _ "go-spring.org/starter-redigo"
)

// 两个 handler 共享的 service label；conf/ratelimit.properties 里的规则以它为键，
// 它也是预算按之保存的 scope。
const service = "ratelimit-redis:api"

func init() {
    // 名为 api 的 Server bean（server.go）挂上两个"副本"的路由。
    gs.Provide(func(runtime *outbound.Runtime) StarterHTTPServer.Server {
        return &apiServer{runtime}
    }).Name("api")
}

func executor(runtime *outbound.Runtime) chain.Executor {
    return runtime.ExecutorFor("ratelimit-redis", service, nil, resilience.TimeoutRetry{})
}

func serve(exec chain.Executor) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        op := chain.Operation{Request: chain.Request{Action: "serve"}}
        err := exec.Execute(r.Context(), op, new(chain.Recorder), func(context.Context, *chain.Round) error { return nil })
        switch {
        case err == nil:
            _, _ = w.Write([]byte("ok"))
        case errors.Is(err, chain.ErrRateLimited):
            http.Error(w, "429 Too Many Requests", http.StatusTooManyRequests)
        default:
            http.Error(w, "executor error: "+err.Error(), http.StatusInternalServerError)
        }
    }
}

func main() { smoke.Run(runTest) }
```

**server.go** —— net/http 入口的 `Server` bean，挂 `/a/`、`/b/` 两条路由：

```go
type apiServer struct {
    runtime *outbound.Runtime
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
    s, err := StarterHTTPServer.NewInstance(config)
    if err != nil {
        return nil, err
    }
    out := d.runtime
    mux := s.ServeMux
    mux.Handle("/a/", serve(executor(out)))
    mux.Handle("/b/", serve(executor(out)))
    return s, nil
}
```

**source.go** —— 把 `conf/ratelimit.properties` 作为限流规则根的文件源注册进容器
（`source.FileSource[resilience.RateLimitSettings]`，同时导出为 `source.Source` 与 `gs.Runner`）。

**conf/app.properties** —— 上述用到的全部配置面，含注释：

```properties
# HTTP 入口（starter-http/server）；Server bean 以条目名 api 命名并挂载路由。
spring.http.api.addr=127.0.0.1:9090

# --- redis 客户端（归 starter-redigo；计数器通过它计数）-------------------
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379

# --- 本 starter 的配置块 ------------------------------------------------------
# client 指名提供共享计数器的 *gredis.Client bean（必填）。
spring.redis-ratelimit.client=cache
```

**conf/ratelimit.properties** —— 预算本身，是治理规则（`RateLimitSettings`），不是 starter 配置。
该根有独立 source，key 不带前缀：

```properties
# 两个 handler 都声明 action "serve"，因此共享同一接口预算。
services[0].service=ratelimit-redis:api
services[0].rules[0].action.exact=serve
services[0].rules[0].limiter=redis:token-bucket
services[0].rules[0].rate-limit=2
services[0].rules[0].burst=5
```

**验证**（本地 Redis，例如 `examples/basic/docker-compose.yml`）：

```bash
docker compose up -d
go run . &
for i in $(seq 1 10); do curl -s -o/dev/null -w '%{http_code}\n' localhost:9090/a/; done
# 前 5 个（burst）→ 200，其余 → 429；/b/ 花的是同一个预算
```

可运行的 [examples/basic/](examples/basic/) 断言共享预算与补充（10 次交替请求恰好 5×200 + 5×429，
等待约 2.2 秒后又放出至少 2 个令牌）；`examples/basic/check.sh` 用 docker compose 包起来。

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-redigo + starter-ratelimit-redis
  └─ gs.Module(gs.OnProperty("spring.redis-ratelimit"))
        └─ conf.Bind(p, &c, "${spring.redis-ratelimit}") → Config{Client}
             ├─ Config.Client 必填（value tag + expr），启动报错会点名它
             └─ r.Provide(func(client gs.Lazy[*gredis.Client]) *gredis.RateLimitProvider {
                    return gredis.NewRateLimitProvider(client)
                }, gs.TagArg(c.Client)).Name("redis").As[ratelimit.Provider]()

gs.Run()
  ├─ ratelimit.Factory 收集容器里所有 ratelimit.Provider bean，按 Algorithms() 的算法名建索引
  ├─ 本 starter 的 provider 导出 `redis:token-bucket` 算法
  ├─ resilience manager 用同一个 Factory 构建 executor 的限流阶段
  ├─ bean 装配：client 指名的 *gredis.Client 以 gs.Lazy 槽按名注入，
  │     首次计费时 Get() 取值（client 自己的治理需要 provider，Lazy 槽解开构造环）
  └─ SIGTERM：无需释放——provider 与 limiter 自身不持有连接，limiter.Close 为空操作；
                 redis 客户端的 Close 归 starter-redigo
```

### 2.2 一次 Execute 调用，逐层

`exec.Execute(ctx, op, rec, fn)`，规则 `limiter: redis:token-bucket, rate-limit: 2, burst: 5`：

1. executor 按操作身份（service/action）匹配规则，经 `ratelimit.Factory` 为该规则取出/构建
   `Limiter`。规则不写 `limiter` 时默认 `token-bucket`（进程内算法）；要花共享存储必须显式写
   `limiter: redis:token-bucket`。
2. 限流阶段对每次尝试调用 `Limiter.Allow(ctx, policy, 1)`（3 参）。`scope` 是**规则身份**
   （`ruleKey`）：服务级规则用 service label 本身，动作规则在其后追加 `#exact:<action>` 或
   `#prefix:<prefix>`，因此同一服务的两条规则各有独立预算。首次计费在熔断闸门之前（被限流的调用
   不消耗半开试探许可）；重试的每次尝试也重新计费。
3. `RateLimit` 为零直接放行为无限流，**不碰 Redis**。规则丢失意味着完全没有限流：这是治理
   配置的症状，不是存储的症状。
4. 超限拒答有 10ms 内存缓存：最近的拒答仍在有效期内时不再访问 Redis；放行（消耗预算）总是
   访问 Redis。
5. 原子 Lua 脚本在 Redis 内执行，键为 `ratelimit:<scope>`（`tokens` + `ts` 的 hash），
   EVALSHA 优先，NOSCRIPT 时回退 EVAL 并让服务端缓存脚本：按 `elapsed × rate` 补充并以 `burst`
   封顶、够则扣减、`HSET` 新状态、`EXPIRE` 到 `ceil(burst/rate)+1` 秒（空闲键自删）。
6. 脚本回答 1 或 0。因为状态在 Redis，所有花同一个键的副本共享一个预算——本 starter 的全部
   意义所在。
7. 0 以 `chain.ErrRateLimited` 返回；调用方回 429（示例与 gateway 都如此）。
8. `Burst <= 0` 在存储内部缺省为 `max(1, int(RateLimit))`。
9. 计数器存储的流量走该 client 的完整治理路径（超时、熔断、span 等齐全）；executor 在存储调用
   周围打上上下文标记，charge 看到标记就跳过自己的限流阶段，因此存储不会限流自己的流量。
10. Redis 故障时默认 fail-open：`Allow` 返回错误，executor 打 Warn 后放行；规则设
    `deny-on-failure=true` 时改为 fail-closed（调用以包含底层错误的错误失败）。

### 2.3 存储不做的事

- 不实现滑动/固定窗口：provider 只导出 `redis:token-bucket`，其他算法名在文档 apply 时被
  Factory/`New` 拒绝，而不是悄悄按令牌桶计数。共享预算的正确性来自那条原子脚本，而窗口无法
  廉价地套进一条脚本。
- 不排队、不支持 warm-up：`Provider.Validate` 在文档 apply 时拒绝 `max-wait > 0` 与
  `warm-up > 0`，超限单位立即被拒绝。等一个令牌意味着轮询 Redis；排队留给内存存储。
- 自身不记指标——被限流的调用体现在 executor 观测层的 `resilience.error_type=rate_limited` 上。
- 不裁决：拒绝超限调用、计数器出错时放行还是拒绝，都是 executor 的决定。

---

## 3. 配置参考

所有键都在 `spring.redis-ratelimit` 下（精确匹配，无宽松形式）。配置块存在即武装本 starter；
其下不应再有别的键。

| 键 | 类型 | 缺省 | 行为 / 交互 | 配错的后果 |
|----|------|------|-------------|------------|
| `client` | string | — | **必填。** `spring.redis.<client>` 下 `*gredis.Client` bean 的名字；绑定期以 `expr:"$ != ''"` 校验，注册 bean 时以 `TagArg(c.Client)` 指名的 `gs.Lazy[*gredis.Client]` 注入。 | 为空 → 启动失败并点名 `Config.Client`；名字没有对应 bean → 启动期 bean 装配失败。 |

⚠ 限流参数（`rate-limit`、`burst`、`limiter`、`window`、`max-wait`、`warm-up`、`cold-factor`、
`deny-on-failure`）**不是** starter 配置：它们是治理规则文档上按 service 生效的
`ratelimit.Policy` 字段。

---

## 4. 验证与故障演练

### 4.1 "副本"之间共享预算

```bash
for i in $(seq 1 10); do
  p=/a/; [ $((i%2)) -eq 1 ] || p=/b/
  curl -s -o/dev/null -w "%{http_code} " localhost:9090$p
done; echo   # 恰好 burst 个 200 交替落在 /a/ 与 /b/，其余 429
```

Redis 中的状态（规则是 `action.exact=serve`，scope 为 `ratelimit-redis:api#exact:serve`；
服务级规则 `action.exact=-` 的 scope 是裸的 service label）：

```bash
redis-cli hgetall 'ratelimit:ratelimit-redis:api#exact:serve'   # tokens + ts
redis-cli ttl 'ratelimit:ratelimit-redis:api#exact:serve'       # ceil(burst/rate)+1
```

### 4.2 突发与补充演练

配 `rate-limit: 2, burst: 5`：先抽干预算（5×200），再等约 2.2 秒确认连续补充（`curl` 循环 →
至少 `rate × 秒数` 个新的 200）。示例正是自动做这件事。

### 4.3 Redis 故障演练

停掉 Redis（`docker compose stop redis`）：每次 `Allow` 报错，默认 executor 放行，于是各端点继续
回 200——计数器后端坏掉意味着不限流，而不是故障；规则设了 `deny-on-failure=true` 时调用失败。
恢复 Redis 即恢复限流。

### 4.4 经 starter-gateway

没有任何按路由的东西：本 starter 配好后，一条路由的预算已经由所有 gateway 副本共享，过滤器
只写预算。

```properties
spring.gateway.routes.api.filters=rateLimit(rate=100)
```

### 4.5 冒烟测试

```bash
cd examples/basic/ && ./check.sh    # docker 门控：compose 起 redis，跑自断言示例
```

---

## 5. 排错

| 症状 | 可能原因 | 处理 |
|------|----------|------|
| 启动失败并点名 `Config.Client` / `spring.redis-ratelimit.client` | 配置块存在但 `client` 为空或缺失 | 填成已存在的 `spring.redis.<name>`。 |
| 装配计数器存储时启动失败（没有名为 `<x>` 的 `*gredis.Client` bean） | `client` 指的是没配置的 redis 实例 | 补上 `spring.redis.<x>`（或改正名字）。 |
| 各副本各自限流 | 没有存储被贡献（每个 executor 保持自己的私有预算），或副本指向不同 Redis 实例，或规则没写 `limiter: redis:token-bucket`（默认走进程内算法） | 每个副本都配置本 starter，指向同一个 Redis，并在规则里点名 `redis:token-bucket`。 |
| 完全不限流，全是 200 | 该 service 的 policy `rate-limit: 0`，或 Redis 不可达（默认 fail-open） | 在规则文件里给正数 `rate-limit`；检查 Redis。 |
| 文档被拒绝，提示 unknown algorithm / 不支持该算法 | 规则要求 `limiter: sliding-window` 等本存储没有导出的算法 | 把上限建模成 `rate-limit`/`burst` 并使用 `redis:token-bucket`，或让窗口算法继续用内存存储。 |
| 文档被拒绝，提示不能排队或不能 warm-up | 规则设了 `max-wait > 0` 或 `warm-up > 0`，`Provider.Validate` 在 apply 时拒绝 | 去掉这两个参数（排队/预热留给内存存储）。 |
| 文档没配限流的应用完全没有限流 | 没有匹配规则时，所有 executor 都是直通 | 给该 label 配一条带正数 `rate-limit` 的规则；本 starter 只搬计数器。 |

---

## 6. 设计健康度

| 指标 | 值 |
|------|-----|
| 配置键数 | 1 |
| 必填 | 1（`client`） |
| 快速上手外部依赖 | 1（Redis） |
| "注意"条目 | 3（只支持令牌桶、不排队/不预热、默认 fail-open） |

设计要点：

- `ratelimit.Factory` 按算法名收集全部 `Provider` bean；同一算法被两个 provider 导出会在装配期报错。
  计数器存储至多一个，由容器收集，不存在按路由/存储名的注册表。
- provider 不直接持有上游 SDK 客户端，而是经 `gs.Lazy[*gredis.Client]` 取家族客户端，并把计数流量
  放进它的完整治理路径（构造环由 Lazy 槽解开）。
- 存储的边界（只支持令牌桶、不排队/不预热、默认 fail-open 可切 fail-closed）是刻意的：共享预算的
  正确性来自那条原子脚本。
