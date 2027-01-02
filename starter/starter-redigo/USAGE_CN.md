# starter-redigo 使用说明 — 参考手册

详细使用文档。概览见 [README_CN.md](README_CN.md)。所有行为声明均已对照当前源码
（`starter.go`、`config.go`、`driver.go`、`client.go`、`conn.go`）与家族客户端
`go-spring.org/cloud/redis`、可运行的
[examples/basic/](examples/basic/)（及同级示例 `examples/discovery/`、`examples/driver/`）。
**redigo 语义（协议命令、连接模型、上游行为）见 [redigo 官方仓库](https://github.com/gomodule/redigo)**
——本文只写 go-spring 的增量：配置绑定、治理链、可观测、发现与扩展点。

**激活条件**：任一声明了 `backend=redigo` 的 `spring.redis.<name>` 条目。每个被认领的
条目创建一个名为 `<name>` 的 `*gredis.Client` bean，并附带一个 `cache.Cache` bean
`redigo:<name>`；`health` 默认 `true` 时再创建一个名为 `redigo:<name>` 的
`health.Indicator`。前缀是**能力**——调用方注入的是中性的 `cloud/redis` 客户端——因此实现是
条目的值，另一个 redis 后端可以共享这张表。

---

## 1. 完整工程示例

一个包含静态池、发现池、用户命令拦截器与 cache 门面的服务（可运行的等价实现见
[examples/basic/](examples/basic/) 与 [examples/driver/](examples/driver/)）。文件树：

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
    go-spring.org/cloud           latest   // cloud/redis 家族客户端与治理运行时
    go-spring.org/spring          v1.3.x
    go-spring.org/starter-redigo  latest
    go-spring.org/starter-actuator latest  // 可选
    go-spring.org/starter-otel     latest  // 可选
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-redigo"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** —— 注入客户端、注册拦截器并执行命令：

```go
package service

import (
    "context"
    "fmt"

    "go-spring.org/cloud/cache"
    gredis "go-spring.org/cloud/redis"
    "go-spring.org/spring/gs"
)

type Service struct {
    // 始终注入家族客户端 *gredis.Client：Get/Set/... 等类型化命令都在它上面，
    // NewCommand 覆盖原始命令。名为 "redigo:main" 的 cache.Cache bean 暴露同一个实例的缓存门面。
    Main      *gredis.Client `autowire:"main"`
    Discovery *gredis.Client `autowire:"discovery"`
    Cache     *cache.Cache   `autowire:"redigo:main"`
}

// Setup 在全部 bean 装配完成后、正式流量开始前运行（gs.Runner）。
type Setup struct {
    Main  *gredis.Client `autowire:"main"`
    Cache *cache.Cache   `autowire:"redigo:main"`
}

func (s *Setup) Run(ctx context.Context) error {
    // 在流量前注册拦截器；后注册的在外层。
    s.Main.Use(func(next gredis.CommandHandler) gredis.CommandHandler {
        return func(ctx context.Context, b *gredis.CmdBase) error {
            if b.Cmd() == "GET" && len(b.Args()) == 1 && b.Args()[0] == "local:skip" {
                b.SetResult("served-locally", nil) // 短路：不开 span、不占熔断配额
                return nil
            }
            return next(ctx, b)
        }
    })

    if _, err := s.Main.Set(ctx, "key", "value").Result(); err != nil {
        return err
    }
    v, err := s.Main.Get(ctx, "key").Result()
    if err != nil {
        return err
    }
    fmt.Println("get:", v)

    // 经缓存门面写入（JSON 编码，TTL 以整数秒计）。
    return s.Cache.Set(ctx, "user:1", "demo", 60)
}

func init() {
    gs.Provide(&Service{}).As[gs.Rooter]()
    gs.Provide(&Setup{}).As[gs.Runner]()
}
```

**conf/app.properties**：

```properties
# --- main 实例：静态地址 + 启动探测 ------------------------------------------
spring.redis.main.backend=redigo
spring.redis.main.addr=127.0.0.1:6379
spring.redis.main.ping=true
spring.redis.main.pool.max-active=20
spring.redis.main.pool.max-lifetime=2m

# --- 发现实例：addr 被忽略，每轮寻址时从发现后端选端点 -----------------------
# 需先注册一个名为 default 的 discovery 后端（示例见 examples/discovery/discovery.go）。
spring.redis.discovery.backend=redigo
spring.redis.discovery.service-name=redis-cluster
spring.redis.discovery.discovery=default
spring.redis.discovery.pool.max-lifetime=30s

# --- 健康 -------------------------------------------------------------------
spring.redis.main.health=true

# --- actuator + otel ----------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.metrics.exporter=prometheus
```

**验证**（与 [examples/basic/check.sh](examples/basic/check.sh) 同构）：

```bash
docker run -d -p 6379:6379 redis:7
go run .                          # 地址错误时 ping 让启动失败
curl -s :9370/readyz              # components 含 redigo:main、redigo:discovery
redis-cli GET key                 # "value"——经治理链读写
curl -s :9370/metrics | grep db.client
grep _app_redis_access app.log    # 每次调用一条访问记录
```

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-redigo
  └─ init():
       starter.Component("redigo", Kind("redis"), Claims("${spring.redis}", "redigo"))
       gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")
  └─ 任一 spring.redis.* key 存在时 gs.Module(OnProperty("spring.redis")) 触发
        └─ conf.BindByBackend[Config](p, "${spring.redis}", "redigo")
             每个 backend=redigo 的 <name> 一份 Config
              ├─ r.Provide(newClient, ContextArg, ValueArg(name), ValueArg(c), TagArg(c.Driver))
              │      .Name(name).Destroy((*gredis.Client).Close)
              ├─ health 为 true 时
              │    r.Provide(func(w *gredis.Client) *health.Indicator { ... }, TagArg(name))
              │      .Name("redigo:" + name)
              └─ r.Provide(*cache.Cache "redigo:<name>", TagArg(name))  // 惰性，无人注入不实例化

gs.Run()
  ├─ newClient：RequireAny(addr, service-name) → d.CreateClient(ctx, name, c, runtime)
  │    DefaultDriver.CreateClient：
  │      label.ServiceLabel("redigo", service-name, addr) → TLS.BuildClient()
  │      → UsesDiscovery(service-name) ?
  │          runtime.DiscoveryChain(ctx, "redigo", discovery, service-name, scheme)
  │        : loadbalance.NewStaticPool(label, addr)
  │      → connpool.NewPool(Dial=dialRaw, MaxActive/MaxIdle/MaxLifetime, Validate=借出前 PING)
  │      → gredis.NewClient(runtime, ClientConfig{System:"redigo", Service, Picker, Pool, TimeoutRetry}, terminal)
  │      → 客户端装配完成：identity、governance、观测与每轮寻址都已生效
  │    ping=true 时 w.Probe(ctx)（1 秒预算、旁路 executor）；失败则 w.Close() 并中止启动
  └─ SIGTERM → (*gredis.Client).Close：picker.Release（若实现）→ terminal.Close（关池）→ exec.Close；
        Close 幂等
```

一次 `Client.Close` 同时拆掉寻址链、连接池与 executor；新鲜度在发现后端内部，没有每池的
watch 需要停。

### 2.2 命令洋葱 —— 每条命令折叠一次

`Client` 内嵌类型化命令面（`Get`/`Set`/...）；每条命令在 `Cmd.Result()` 时执行当前
`CommandHandler` 链。`Use` 每次注册把已有链包一层（**最后注册的在最外层**）：

```
用户拦截器（CommandInterceptor；pipeline 走 UseBatch 的批拦截器）
  → handle / handleBatch：构建操作身份（chain.DBOp）
    → chain.Run(exec, op, …, chain.AsSuccess(gredis.ErrNil))
      → observe（最外层：span、调用级/尝试级时延直方图、访问日志）
      → resilience（限流/熔断/超时/重试循环；重试重新驱动内层）
      → loadbalance（每轮选端点、排除本调用已失败端点、回写轮次结果）
      → fault（最内层；注入的错误不作为端点证据）
      → terminal.Do / terminal.Batch（按本轮地址取池化连接执行）
```

- **用户拦截器最外**：一层可以不开 span、不写访问日志、不占熔断/限流配额地短路，可以改写
  ctx 或通过 `CmdBase.SetArg` 改写参数，也可以只观察结果。想让命令计入统计的观察型层必须调
  `next`。命令词不可改写。
- **操作身份在 executor 之前构建**：`handle` 用 `cloud/redis` 的 `operation` 构造 `chain.Operation`
  （`db.system`、`db.operation`、`db.statement` 等，见 §2.3），一次 `Execute`——含策略驱动的
  全部重试——共用同一个操作身份，因此共用一个 span 和一条访问日志。
- **executor 在最外层负责发射与保护**：`observe` 包在 `resilience` 之外；`resilience` 的
  重试循环驱动内层，`loadbalance` 为**每一轮**选端点——重试即重选，排除本次调用已失败的
  端点——并恰一次回写轮次结果。`gredis.ErrNil`（miss）经 `AsSuccess` 判为成功，**miss 永不
  触发熔断**。
- 单命令拦截器（`Use`）与批拦截器（`UseBatch`）是两条独立的链：`Use` 的层看不到 pipeline。
  `Use`/`UseBatch` 直接替换客户端上的链字段，应在流量开始前注册（例如 bean 构造期间或
  `gs.Runner` 中）。

### 2.3 一条命令逐层走读：`c.Get(ctx, "key").Result()`

1. 调用 `c.Get(ctx, "key")` 构造 `*Cmd[string]`（命令 `GET`、参数 `key`、key 位置）；`Result()` 在构造时
   的 ctx 上执行当前命令链。
2. 用户拦截器（若有）先跑；可改写参数或设置结果短路。
3. `handle` 构建操作身份：span 名为 `GET`（`Request.Action`），标签 `db.system=redigo`、
   `db.operation=get`（命令小写），`db.statement=GET key`（命令 + 首个参数，值永不入日志，
   截断到 512 字节）。带 statement 的调用成功日志降为 Debug，`PING` 同样把成功日志降为 Debug；
   key 只走 span/日志、永不进指标标签。
4. `chain.Run` 中 `observe` 开 span；`resilience` 申请限流/熔断许可、按策略驱动超时与重试；
   每轮 `loadbalance` 选端点，`terminal` 取该端点的池化连接并调用 `DoContext(ctx, "GET", "key")`。
5. 命中返回 bulk string，由 `Cmd.Result()` 扫描为 `string`；miss 映射为 `gredis.ErrNil`
   （`redis: nil`），服务端回复错误包装为 `chain.AnswerError`（不是端点故障证据）后原样返回。
6. `observe` 发射：span 结束，记录 `db.client.operation.duration`（整次调用）与
   `db.client.attempt.duration`（每次尝试），并通过 tag `_app_redis_access` 写访问日志
   （字段含 `system`、`service`、`status`、`duration_ms` 等）。

补充：

- 未在类型化命令面覆盖的命令用 `gredis.NewCmd[T](ctx, c.NewCommand("CMD", args...)).Result()`；
  `CmdBase.Result(ctx)` 返回原始 pair，`gredis.Scan[T]` 做类型转换。
- `PING` 作为普通命令执行时仍发 span/指标（成功日志降 Debug）；`Client.Probe` 是另一条路，
  旁路整个治理链，不产生任何 span/指标/访问日志（见 §2.4）。
- pipeline：`pl := c.Pipeline(); g := pl.Get(ctx, "k1"); pl.Flush(ctx)`。整批作为**一次治理调用**
  执行（一个 `pipeline` 操作、一个 span、一轮、一个 peer）；`max-batch-size` 把一次写切成连续
  分块。某块传输失败时整批中止：失败块中未答命令携带该错误（可能已执行），后续块中的命令为
  `gredis.ErrNotSent`。批内的 miss 是槽位里的 nil，扫描为类型零值而不是 `ErrNil`。含非幂等命令
  的批不要通过策略声明重试。`Flush` 的 ctx 约束整批。
- 类型化命令与 pipeline 的对比：单命令 miss 可区分为 `ErrNil`；pipeline 中缺失 GET 读成 `""`，
  与真实空值不可区分。

### 2.4 一条池化连接的生命周期

```
c.Get(ctx, "key").Result()——不持连接
  └→ 每条命令：链 → 每轮寻址选端点
       └→ connpool.Acquire(peer.Addr)：该端点有空闲连接？复用（空闲 ≥1s 时先 PING 校验）
            └─ 否则拨号：TCP（受 ctx/connect-timeout 约束）→ TLS 握手 → AUTH → SELECT db
       └→ 执行命令 → 成功/服务端回复错误：归还（park）；传输失败：丢弃
  └→ Client.Stats() 读取实时池计数
停机：Client.Close()（容器销毁调用，幂等）——寻址链、连接池、executor
```

`pool.max-active` 是每**端点**的连接上限（N 个端点最多 N×pool.max-active 连接）；某端点预算
耗尽时借连接方按其 context 的时限等待。`Client.Probe` 走同一条 `picker → terminal.Do` 的物理
道路（`PING`），但使用 1 秒独立预算并旁路 executor。

---

## 3. 逐 key 行为参考

所有实例 key 位于 `spring.redis.<name>.` 下。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `backend` | string | — | **必填。** 只有 `redigo` 会被本 starter 认领。 | 缺失或填其它 backend → 条目不被认领。 |
| `driver` | string | — | 指定装配本实例的 `Driver` bean 名。留空则继承 `spring.redigo.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 | 指定 bean 不存在 → 启动失败。 |
| `spring.redigo.default-driver` | string | — | 族级键，放在本实现自己的前缀下，与共享的 `spring.redis` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。 |
| `addr` | string | — | 静态目标。⚠ `addr` / `service-name` 至少其一（`RequireAny`）。 | 都缺 → 启动报错；都配且走发现 → `service-name` 生效，`addr` 被忽略并打 Warn；mesh 模式下 `addr` 生效，`service-name` 被忽略。 |
| `service-name` | string | — | 经发现解析地址；每轮寻址选端点，重试重选并排除已失败端点；配合 `pool.max-lifetime` 回收连接。 | 后端未注册或未配 `discovery` → 启动报错。 |
| `scheme` | string | — | 把发现端点收窄到单一 scheme。仅 service-name 时生效。 | — |
| `discovery` | string | — | 用哪个发现后端（bean 名）。由 `outbound.Runtime.DiscoveryChain` 解析；没有家族级回退：条目自己命名后端。 | service-name 已设但未配置或名字无对应 bean → 启动报错。 |
| `password` | string | — | 拨号认证密码。 | 配错 → 首次拨号（或 ping）失败。 |
| `username` | string | — | Redis ACL 用户名；非空时才附加到 `DialOption`。 | 配错 → 首次拨号失败。 |
| `db` | int | 0 | 每条新连接在 `DialContext` 内执行 `SELECT`（`DialDatabase`），受建连预算覆盖。 | 越界 → 拨号失败。 |
| `pool.max-active` | int | 10 | 每**端点**的 MaxActive（N 个端点最多 N×该值连接）；`<= 0` 归一为默认 10。 | 过小 → 等待时延，不报错。 |
| `pool.max-idle` | int | 5 | 每端点空闲栈深度（MaxIdle）；`<= 0` 归一为默认 5。 | 大于 max-active 无意义。 |
| `pool.max-lifetime` | duration | 2m | 连接总年龄上限（不是空闲时长）；在归还与复用时退役，不会在使用中途关闭；0 关闭限制。较短值利于发现流量切换。 | 很大 + discovery → 老端点滞留。 |
| `max-batch-size` | int | 0 | 一次 pipeline 写在一条连接上携带的最大命令数；超出则分成连续多块发送，调用方仍看到一次调用；0 表示一次写完。 | 负数 → 绑定报错。 |
| `timeout` | duration | 0 | 整次 `Execute` 的墙钟预算（含重试与退避），入口一个 context deadline 覆盖所有阶段。留 0 时静态基线按 `Conservative` 取 3s；推送文档中的规则优先。 | 太小 → 调用被 `chain.ErrCallTimeout` 截断。 |
| `connect-timeout` | duration | 0 | 每轮**建连**预算（池等待、TCP 拨号、TLS 握手、AUTH/SELECT），经 `chain.RoundFrom` 落到拨号点与 connpool；留 0 时按 `Conservative` 取 1s；只收紧不放宽。 | 太小 → 正常慢建连失败；黑洞地址可按预期快速失败。 |
| `retry-writes` | bool | false | 解除写命令（以及含写命令的 pipeline）的不重试保护：只有设为 true，治理 `retry.*` 才会重发写命令。 | 默认写了重试规则也不会重发写命令；设为 true 后重复执行由配置者负责。 |
| `retry.*` | group | 全 0 | 静态重试基线：`max-retries`（额外尝试次数，0 = 不重试）、`initial-interval`、`multiplier`、`max-interval`、`randomization-factor`、`retry-budget`（仅标签级规则，限制在执行器中同时在途的重试数）。推送规则优先。 | `retry-writes=false` 时写命令不重试；设为 true 后非幂等命令配重试 → 重复执行。 |
| `tls.*` | group | off | 共享 `security.TLSConfig` 块：`enabled`、`ca-file`、`cert-file`、`key-file`、`server-name`、`insecure-skip-verify`。 | 配一半 / 证书读取失败 → `TLS.BuildClient()` 启动报错。 |
| `ping` | bool | false | 可选启动探测：`Client.Probe` 拨一条连接执行一次 `PING`（1 秒预算，旁路 executor）。⚠ 默认关——池是惰性的，坏地址要到首条命令才暴露。 | 期待 fail-fast 却没开 → 启动"成功"，首个请求失败。 |
| `health` | bool | true | 注册 `redigo:<name>` 指示器（`Probe` 即 `Client.Probe`）；false 让池不卷入聚合健康。 | false → readiness 静默漏掉该池。 |

> 连接、读、写的上界由治理层给（实例上的 `timeout` / `connect-timeout`），不是池的旋钮。
> `connect-timeout` 覆盖**整个建连过程**——取池槽位、TCP 拨号、TLS 握手、AUTH/SELECT 初始化——因为
> 用户理解的"建连"就是"拿到一个能用的连接"；驱动只保留传输地板（3s 读/写），受治理 deadline 覆盖。

**扩展点**：

- `Client.Use(...gredis.CommandInterceptor)` / `Client.UseBatch(...gredis.BatchInterceptor)` —— 命令与批的
  两条洋葱；`CommandHandler` 签名 `func(ctx context.Context, b *gredis.CmdBase) error`，后注册在最外层。
- `Client.NewCommand(cmd, args...)` + `gredis.NewCmd[T]`/`gredis.Scan[T]` —— 类型化命令面之外的逃生口。
- `Driver` **bean** —— 装配扩展点。接口签名
  `CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*gredis.Client, error)`。
  启动器无条件注册内置 `DefaultDriver`——用户 Driver bean 不覆盖任何东西，两者并存。提供构造函数返回
  `StarterRedigo.Driver` 的 bean 并给它命名即可（`gs.Provide(func() StarterRedigo.Driver {...}).Name("corp")`；
  `examples/driver/` 的 `AnotherRedisDriver` 演示委托 `DefaultDriver.CreateClient` 的写法）。两种定制形态：
  ADD（调 `DefaultDriver.CreateClient` 或内嵌 `DefaultDriver`，再用公开 API 定制返回的 `*gredis.Client`）或
  REPLACE（自行构造后经 `gredis.NewClient` 返回，并负责标准装配会做的事，包括 `Client.Probe` 所需的
  `Picker` 与资源释放）。因 driver 是 bean，公司 driver 可在装配期注入自己配置文件绑定的输入。
  每个条目按名选择自己的 Driver：`spring.redis.<name>.driver = <bean 名>`；留空则继承
  `spring.redigo.default-driver`（族级键，写一次作用于全部条目）；它也留空则取容器中唯一的
  `Driver` bean，仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 之后两处皆空即启动报错。
  指定的 bean 不存在则启动失败。

---

## 4. 验证与故障演练

### 4.1 经 actuator 验证健康

```bash
curl -s :9370/readyz            # redigo:main 执行 Client.Probe（一次 PING，1 秒预算，旁路 executor）
docker stop <redis>; curl -s :9370/readyz   # 503
```

### 4.2 验证访问日志与 span

```bash
redis-cli SET probe 1
grep _app_redis_access app.log | tail -1
# 调用结束/失败各一条；带命令摘要的字段为 db.statement（命令 + 首个参数，不含值）
curl -s :9370/metrics | grep -E 'db_client|connpool'  # 时延直方图、连接池水位
```

### 4.3 验证发现地址回收

用 `discovery` 实例（`service-name` + `discovery=<后端名>` + `pool.max-lifetime=30s`），迁移/扩缩后端 Redis；
`Stats()`（Active/Idle/Endpoints）显示 30s 内连接回收到新端点——无需重启、无需重建客户端。

发现池的策略归治理管，不是写死的：`outbound.Runtime.DiscoveryChain` 在构造期把解析器绑定到
受治理的 `loadbalance.Chain`（经 `runtime.LoadBalance.Chain(resolver, serviceLabel)`），注册在实例标签
`redigo:<service-name>` 下，所以该标签命中的
`spring.governance.client.loadbalance.services[N].balancer` / `request-failures` / `suspend-for` 会生效
（规则变更重建链，下一次选点即走新策略）。轮次结果恰一次回写给 balancer 的 tracker。
直连（只配 `addr`）的池使用 `loadbalance.NewStaticPool`，没有候选集，这些 key 对它无效。
详见 `cloud/governance/README.md`。

### 4.4 验证缓存抽象接线

```go
_ = s.Cache.Set(ctx, "k", "v", 60)       // 经 *cache.Cache 门面；60 = ttl 秒
var v string
err := s.Cache.Get(ctx, "k", &v)         // JSON 解码进指针
```

门面 miss 返回 `cache.ErrMiss`；裸命令 miss 返回 `gredis.ErrNil`——边界映射在
`cloud/redis/bytecache.go`。门面写入的值经裸 `GET` 读到时是 JSON 字节。
`cache.ByteCache.SetBytes` 的非正 TTL 表示不过期，正 TTL 追加 `EX ttlSeconds`。

### 4.5 拦截器短路演练

命中拦截器的 key（§1 的 `GET local:skip`）：直接返回应答，且**没有**新增
`_app_redis_access` 行、不占熔断配额——证明用户层在两者之外。改调 `next` 则恢复完整插桩。

### 4.6 ping 演练

`ping=true` + 错误 `addr`：启动报 "redis: startup ping failed"。设为 false：
启动成功而首条命令失败——这正是该 key 控制的取舍。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 启动正常，首条命令 "connection refused" | 池惰性；`ping` 关着 | 开 `ping=true` 获得 fail-fast。 |
| 启动报 "redis: startup ping failed" | 地址/认证/TLS/发现不通 | 它拨一条裸连接执行 PING；修连通性。 |
| 启动报 "one of addr/service-name required" | 两个 key 都没配 | 恰好配一个。 |
| 启动报 "instance routes by service-name but sets no discovery backend" | 配了 `service-name` 却没写 `discovery`，或名字指向不存在的 bean | 写 `discovery=<后端 bean 名>`。 |
| 拦截器不生效 | 注册晚于命令执行（`Use` 无锁改写链，应在流量前注册） | 在 bean 构造期或 `gs.Runner` 中注册。 |
| span 没挂到请求 trace | 调用方 ctx 没有父 span | 从带 trace 的请求 ctx 构造命令。 |
| 完全没有 span/指标/日志 | 未导入 starter-otel | 导入 starter-otel 安装 provider。 |
| 时延尖刺但无报错 | 池耗尽或端点等待 | 调大 `pool.max-active`；盯 `Stats()`。 |
| 自定义 driver 的客户端没有治理/插桩 | driver 自行构造却没有经 `gredis.NewClient` 装配 | 返回由 `gredis.NewClient`（或 `DefaultDriver.CreateClient`）构建的客户端。 |
| 怀疑 miss 触发熔断 | 不会——`ErrNil` 经 `AsSuccess` 判为成功 | 找真实失败。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 17 个顶层 key（含 pool / timeout-retry / addressing / tls 嵌块） |
| 其中必填 | 1（`addr` 或 `service-name`） |
| quickstart 前置外部依赖 | 1（Redis） |
| "注意/坑" 条数 | 6 |

当前设计要点：

- 未设置 `timeout`/`connect-timeout` 时，executor 按 `Conservative` 采用 3s/1s 下限，调用不会无预算运行。
- 建连预算经 `chain.RoundFrom` 到达 connpool 与拨号点；静态读/写超时（3s）只是传输地板。
- 静态地址池没有候选集，`spring.governance.client.loadbalance` 对它是无效配置。
