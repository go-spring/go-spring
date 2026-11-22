# starter-go-redis 使用说明 — 参考手册

详细使用文档。概览见 [README.md](README_CN.md)。所有行为声明均已对照源码
（`starter.go`、`config.go`、`client.go`、`driver.go`、`health.go`、
`bytecache.go`）与可运行的 [example/](example/) 核实——下文括号内为 file:line 抽查点。
**Redis 语义与 go-redis API 见 [go-redis 官方文档](https://redis.io/docs/latest/develop/clients/go/)**
——本文只写 go-spring 的增量。

**激活条件**：任一 `spring.go-redis.instances.*` key（模块为 `OnProperty("spring.go-redis")` 前缀匹配）。
每个 `spring.go-redis.instances.<name>` 条目创建一个名为 `<name>` 的 `*StarterGoRedis.Client` bean，
并附带名为 `redis:<name>` 的健康指示器。

---

## 1. 完整工程示例

一个服务内演示三种拓扑 + cache 门面 + 探针/指标/trace。文件树：

```
demo/
├── go.mod
├── main.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖）：

```
require (
    github.com/redis/go-redis/v9   latest
    go-spring.org/spring           v1.3.x
    go-spring.org/starter-go-redis latest
    go-spring.org/starter-actuator latest   // 可选：readiness + /metrics
    go-spring.org/starter-otel     latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-go-redis"
    _ "go-spring.org/starter-otel"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** —— 注入包装类型，使用完整 go-redis 命令面与 cache 门面：

```go
package service

import (
    "context"

    "go-spring.org/cloud/cache"
    "go-spring.org/spring/gs"
    StarterGoRedis "go-spring.org/starter-go-redis"
)

type Service struct {
    // 始终注入包装类型 *StarterGoRedis.Client。它内嵌 redis.UniversalClient，
    // Get/Set/Incr/Pipeline/PoolStats 被提升，
    // —— 每个条目注册的都是同一个家族 client。
    Main     *StarterGoRedis.Client `autowire:"main"`     // single

    // "main" 实例上的带类型 cache 门面——名为 "go-redis:main" 的
    // *cache.Cache bean（见 §3.4）。
    Cache *cache.Cache `autowire:"go-redis:main"`
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            _ = s.Main.Set(ctx, "key", "value", 0).Err()
            var v string
            _ = s.Main.Get(ctx, "key").Scan(&v)
            _ = s.Cache.Set(ctx, "user:1", map[string]string{"name": "demo"}, 0)
        }
    })
}
```

**conf/app.properties** —— 上面用到的完整配置面：

```properties
# --- single ---------------------------------------------------------------
spring.go-redis.instances.main.addr=127.0.0.1:6379
spring.go-redis.instances.main.pool-size=20
spring.go-redis.instances.main.conn-max-lifetime=2m


# --- 可观测 -----------------------------------------------------------------
# 访问日志（tag _app_redis_access）由 resilience 层发射，经 logger 配置过滤；带 key 的成功记录走 Debug。
# 连接池指标默认开启：observePool 采样器喂家族 connpool Observer，
# 挂在 starter-otel 的全局管线上。

# --- actuator + otel ------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
```

**验证**（先起 Redis：`docker run -d -p 6379:6379 redis`；要用全三种拓扑则用
[example/docker-compose.yml](example/docker-compose.yml)）：

```bash
go run .                          # 任一拓扑不可达则启动期 fail-fast
curl -s :9370/readyz              # readiness 汇入 redis:main
curl -s :9370/metrics | grep connpool   # 家族连接池指标（acquire/idle）
grep _app_redis_access app.log | tail -3  # 每条命令一条访问记录
redis-cli GET key                 # "value"——经 hook 链写入
redis-cli GET user:1              # 经 cache 门面写入的 JSON
```

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-go-redis
  └─ 任一 spring.go-redis.instances.* key 存在时 gs.Module(OnProperty("spring.go-redis")) 触发
        └─ conf.BindEach("${spring.go-redis}") → 每个 <name> 条目一份 Config
              ├─ Provide(newClient).Name(<name>).Destroy((*gredis.Client).Close)
              └─ Provide 名为 "redis:<name>" 的 health.Indicator（由 health 控制，默认开）

gs.Run()
  └─ 构造 newClient [starter.go:129]——先完整装配，再探测：
       ├─ validateConfig → 查 driver → driver.CreateClient(ctx, c, center)
       │    （容器注入唯一的 *governance.Runtime——全家族唯一的注入点；
       │      c.Discovery 已带上家族级 discovery 回退标签，由 Driver 自行解析）
       │    └─ DefaultDriver 建好裸客户端后连同 center 交给 NewClient [client.go:106]
       │         → observePool 采样器（家族 connpool 连接池指标，由 otel.metrics.enabled 门控）
       │         → serviceLabel → center.ExecutorFor("redis", service)
       │              （= inj.WrapClientExecutor(mgr.ExecutorFor("redis", service))；
       │               resilience manager 必填——容器始终提供）
       │         → 走服务发现的条目：Driver 建 center.Loadbalance().Chain(resolver, label)
       │              （建链这一步本身就是治理注册）
       │         → 命令链装配完成：DoContext/Pipeline 直接包住每次调用（我们不再装 hook）
       └─ ping 时在裸客户端上执行启动 HealthCheck（上限 dial-timeout 或 5s）；失败则 Destroy
          释放刚装配好的资源
  ├─ 就绪：探针翻转 UP（指示器执行 HealthCheck）
  └─ SIGTERM → Destroy [client.go:148]：exec.Close → client.Close
```

没有 `Init` 钩子了：旧 Init 做的事（标签、executor、selection 绑定）全部发生在构造函数内，
gs 只需知道如何 DESTROY 这个 bean。

mode 配错必然启动失败；启动 ping 失败也如此——但该探测仅在 `ping=true` 时执行。默认关闭时死 Redis
不会在启动期被发现，而是首条命令失败。

### 2.2 命令路径 —— 治理在哪一层

命令保护**不**走 go-redis 的 hook 链。连接池指标由 observePool 采样器喂给家族 connpool Observer
。命令治理由内嵌的家族 client（cloud/redis）承担，
`Do` 与 `Pipeline` 每次调用直接进 executor：

```
DoContext / Pipeline.Flush
→ 家族 Client（cloud/redis）：chain.Run（熔断/重试/限流 + 发射，唯一发射点）
→ go-redis 核心 → 网络
```

- 没有绕过治理链的逃生口。框架内部流量与拦截器的附带命令（如 TTL 封顶的 EXPIRE）
  走同一条链；不需要被改写 key 的附带命令**不声明 key 位置**，按 key 行动的层自然跳过它
  ——每层自己判断。
- 包装器直接调 executor，被拒绝或失败的调用错误直接返回给调用方——不需要往 redis
  命令上写的侧通道。

### 2.3 一条命令逐层走读：miss 场景下的 `GET user:1`

1. `Do` 构建命令的语义身份：span 名为 `get`（cmd.FullName()），标签
   `db.system`/`db.operation`，key 作为 `db.statement` span/日志细节——截断到 512 字节
   [observe.go]。key 只走 span/日志、永不进指标标签，因为它无界。
2. 家族 Client 向 executor 申请许可（限流/熔断作用域是 service 标签，如
   `redis:127.0.0.1:6379`——按实例而非按命令）。
3. go-redis 执行；key 不存在，返回 `redis.Nil`。
4. `run()` 通过 nil-as-success 谓词（Tolerate）把 `redis.Nil` 判为成功 [client.go]——
   **cache miss 永不触发熔断**，也不会为此重试。
5. resilience 层发射：span 结束，`db.client.operation.duration`（整次调用）与
   `db.client.attempt.duration`（每次尝试）记录，访问日志以**成功**状态写出——miss 是成功操作
   而非错误。它走调用方的 ctx，span 因此挂到请求 trace 上。
6. 调用方拿到的仍是普通 go-redis 那样的 `redis.Nil`。

**pipeline** 场景下 `Pipeline.Flush` 把整批包进一次 executor 运行；当批次根本没执行
（被拒绝或注入故障）时错误直接返回给调用方，回复缓冲保持为空。

### 2.4 服务发现寻址与连接回收（single 模式）

设置 `service-name` 后，DefaultDriver 替换 go-redis 的 dialer：每次新建连接都调用
`lb.Pick()`(round-robin loadbalance.Pool)取一个存活端点 [driver.go:141-154]，resolver 后台保鲜端点集。配合
`conn-max-lifetime`（默认 2m），连接**无需重建客户端**就能换到更新后的地址——这也是默认值
取较短 2m 而非"无限"的原因 [config.go:95-97]。此时 `addr` 不生效——两者都配置时启动会打 WARN 点名被忽略的 `addr`（example 故意配 dummy
`0.0.0.0:0` 来证明这点）。（拓扑仅 single 一期。）
这两种拓扑自己发现节点 [starter.go:174-198]。

**链的策略归治理管，不是写死的。** 它挂着 suspension tracker，由 Driver 交给 `NewClient`（包装体持有）；
建链这一步（`center.Loadbalance().Chain(resolver, label)`）本身就是注册到
`redis:<service-name|master-name|addr>` 的动作，所以 Driver 拿已有的治理中心（center）就能完成注册、不需要额外步骤，该 label 命中的
`spring.governance.client.loadbalance.services[N].balancer` / `request-failures` / `suspend-for` 会**整条重建**——下一次拨号
在全新的 balancer 与 suspension tracker 上走新策略。dialer 把拨号结果喂给 `Complete`，所以 `request-failures` 摘的是**反复连不上**的实例。
`cloud/governance/README.md` §3.1。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.go-redis.instances.<name>.` 下——这里是 `conf.BindEach` 的实例前缀绑定
（不是 starter Pool 的绝对属性引用规则）。

### 3.1 拓扑与寻址

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `addr` | string | — | single 模式目标。⚠ single 模式下 `addr` / `service-name` 至少其一（RequireAny）。 | 都缺 → 启动报错；都配 → service-name 生效，启动 WARN 点名被忽略的 `addr`。 |
| `service-name` | string | — | 经服务发现解析地址。 | 见 §2.4。 |
| `scheme` | string | — | 把发现端点收窄到单一传输 scheme。仅在 service-name 设置时生效。 | — |
| `discovery` | string | — | 用哪个已注册的 discovery 后端。未配置时回退 `${spring.go-redis.default.discovery}`。 | service-name 已设但两层都未配置或名字无对应 bean → 启动报错。 |

### 3.2 连接与认证

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `password` / `username` | string | — | 服务端/ACL 认证。 | 配错 → 启动期 Ping（`ping=true` 时）或首条命令失败。 |
| `db` | int | 0 | 连接时 SELECT。 | 越界 → 首条命令报错。 |
| `pool-size` | int | 10 | 最大连接数。 | 过小 → 突发下排队。 |
| `max-idle` | int | 5 | 最大空闲连接（go-redis MaxIdleConns）。 | — |
| `max-retries` | int | 0 | go-redis 命令重试。⚠ resilience 侧重试也要保持 0——双重重试放大时延，且可能重发非幂等命令（config.go:152-154 注释）。 | 调大 + resilience 重试 → 尝试次数相乘。 |
| `dial-timeout` / `read-timeout` / `write-timeout` | duration | 5s / 3s / 3s | 直传；dial-timeout 同时限定启动 HealthCheck（`ping=true` 时）[starter.go]。 | — |
| `conn-max-lifetime` | duration | 2m | 连接复用窗口；较短值利于发现流量切换。 | 很大 + discovery → 老端点连接滞留。 |
| `tls.*` | group | off | `security` 客户端 TLS（enabled/ca-file/cert-file/key-file/server-name/insecure-skip-verify）。 | 配一半 → `tls.Build` 启动报错。 |
| `ping` | bool | false | 可选启动探测：`HealthCheck` 单次 ping，服务器不可达则启动失败；默认关，未就绪的后端到首次使用才暴露。 | 期待 fail-fast 却没开 → 启动"成功"，首个请求失败。 |
| `health` | bool | true | 为实例注册 `redis:<name>` 健康指示器——与 starter-redigo 同名开关。 | false → 该实例无指示器 bean，不再上报就绪。 |

### 3.3 观测

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `otel.metrics.enabled` | bool | true | 启动连接池指标采样器，喂家族 connpool Observer。无 starter-otel 时为 no-op。 | — |
| `otel.tracing.enabled` | bool | — | **已移除。** 仍可绑定（带此键的配置不会启动失败）但被忽略；设了它会在构造期打一条告警。per-command span 归 resilience 层，这里再发一条就是同一次调用的第二个 span —— 请删掉该键。 | — |

每条命令的 span、时延直方图与访问日志不在此配置：本 starter 只声明命令的语义身份
（`observe.go`），由 resilience 层发射。这没有按实例关闭的开关——它是全家族默认行为。

### 3.4 缓存抽象 bean

除包装类型外，每实例另提供一个 `*cache.Cache` bean（包
`NewByteCache(c)`，直接接收包装体），名为 `go-redis:<redis 实例名>`
[starter.go:87-94]——用 autowire tag `go-redis:<实例名>` 按名注入。无人注入则不实例化，
因此无配置开关。`redis.Nil` 在该边界被映射为 `cache.ErrMiss`
[`bytecache.go`]。

---

## 4. 验证与故障演练

### 4.1 经 actuator 验证健康

```bash
curl -s :9370/readyz | jq .      # components 含 "redis:main"...
docker stop <redis>              # 指示器跑 HealthCheck → 组件翻 DOWN
curl -s :9370/readyz             # 503 OUT_OF_SERVICE
docker start <redis>
```

### 4.2 验证访问日志与指标

```bash
redis-cli SET probe 1
grep _app_redis_access app.log | tail -1
# db.system=redis db.operation=set db.statement=probe status=ok duration_ms=...
# 带 key 的成功记录走 Debug，失败走 Warn——由 resilience 层发射
curl -s :9370/metrics | grep connpool   # 家族连接池指标（acquire/idle）
curl -s :9370/metrics | grep -E 'db.client'          # call 级 + attempt 级直方图
```

### 4.3 验证发现地址回收

```properties
spring.go-redis.instances.main.service-name=redis-cluster
spring.go-redis.instances.main.conn-max-lifetime=30s
```

扩缩/迁移后端实例；在 conn-max-lifetime 内新连接即拨到更新端点（每次拨号经 round-robin pool 选点）。
观察 `PoolStats()`（TotalConns/Hits）或家族 connpool 连接池指标确认无需重启的回收。

### 4.4 验证缓存抽象接线（门面 SET，裸客户端 GET）

```go
_ = s.Cache.Set(ctx, "k", "v", time.Minute)   // 带类型，JSON codec
val, _ := s.Main.Get(ctx, "k").Result()       // 裸客户端读同一 key："v"（JSON 引号字符串）
```

门面存的是 JSON 字节（`cache.Cache` 默认 codec）——裸 GET 拿到编码后的形态。门面 miss
返回 `cache.ErrMiss`，不是 `redis.Nil`。

### 4.5 故障/弹性演练

配好治理规则源后给服务 `redis:<addr>` 设熔断/限流策略；压测并观察拒绝如何出现在
`_app_redis_access` 记录与 resilience observer 的 outcome 计数里。策略可运行时热切换——
executor 无需重启即刷新。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 启动报 "startup ping failed" | 地址不可达/密码错/TLS 不匹配 | 仅在 `ping=true` 时抛出；修连通性或凭据。默认关闭时死 Redis 到首条命令才暴露。 |
| 启动 WARN "addr ... is ignored" | single 模式同时配了 `addr` 和 `service-name` | 无害；删 `addr` 或留着当标签——寻址归服务发现。 |
| 命令正常但健康 DOWN | 指示器带 ctx ping；查 ACL/只读副本 | 看 /readiness 里组件的错误详情。 |
| 注入的 bean 无 span/指标 | 未引入 starter-otel | 执行链与池采样器都挂 OTel 全局；补 import。 |
| 没有访问日志 | logger 配置过滤了 `_app_redis_access` 或 Debug 级别（带 key 成功走 Debug） | 检查 `_app_redis_access` 的 logger 配置。 |
| 怀疑 GET miss 触发熔断 | 不会——redis.Nil 判为成功 [client.go] | 找真实后端错误；miss 已排除。 |
| cache bean 注入失败 | `*cache.Cache` 的 bean 名是 `go-redis:<redis 实例名>`，不是 `<实例名>` | 按 `go-redis:<实例名>` 注入；见 §3.4。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 实例 25 个 + tls 组 + otel(1) |
| 其中必填 | addr / service-name 恰好其一 |
| quickstart 前置外部依赖 | 1（Redis） |
| "注意/坑" 条数 | 6 |

设计嫌疑清单：~~健康指示器无关闭 key~~（已修：`health` 与 redigo 对齐）；~~cache 门面
bean 名取后端实例名而非 `spring.cache` map key~~（已解决：`go-redis:<实例名>` 的 bean 名就是
契约，直接按名注入）；`max-retries`（go-redis）与 resilience 重试的双重重试隐患仅写在配置注释里。
