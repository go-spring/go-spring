# starter-redigo 使用说明 — 参考手册

详细使用文档。概览见 [README.md](README_CN.md)。所有行为声明均已对照源码
（`starter.go`、`config.go`、`pool.go`、`conn.go`、`driver.go`、`health.go`、`bytecache.go`）
与可运行的 [examples/load/wiring_test.go/](examples/load/wiring_test.go/) 核实——下文括号内为 file:line 抽查点。
**redigo 语义（Do/借连接模型、reply 辅助函数）见 [redigo 官方仓库](https://github.com/gomodule/redigo)**
——本文只写 go-spring 的增量。字段布局刻意与 starter-redigo single 模式对齐，两者切换只需
改 import + 前缀。

**激活条件**：任一声明了 `backend=redigo` 的 `spring.redis.<name>` 条目。每个被认领的
条目创建一个名为 `<name>` 的 `*StarterRedigo.Pool` bean，并附带名为 `redigo:<name>`
的健康指示器（`health` 默认 true）。前缀是**能力**——调用方注入的是中性的
cloud/redis Client——因此实现是条目的值，另一个 redis 后端可以共享这张表。

---

## 1. 完整工程示例

一个包含静态池、发现池、用户命令拦截器与 cache 门面的服务。文件树：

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
    github.com/gomodule/redigo     latest
    go-spring.org/spring           v1.3.x
    go-spring.org/starter-redigo   latest
    go-spring.org/starter-actuator latest   // 可选
    go-spring.org/starter-otel     latest   // 可选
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

**service.go** —— borrow/Do 模式 + 拦截器：

```go
package service

import (
    "context"
    "time"

    "github.com/gomodule/redigo/redis"
    "go-spring.org/cloud/cache"
    "go-spring.org/spring/gs"
    "go-spring.org/starter-redigo"
)

type Service struct {
    // 始终注入治理客户端 *StarterRedigo.Client；Do 执行单命令，
    // Get/GetContext/Stats/... 都按原样提升。
    // 它交出的连接都是插桩过的 Conn。
    Main      *StarterRedigo.Pool `autowire:"main"`
    Discovery *StarterRedigo.Pool `autowire:"discovery"`

    // "main" 池上的带类型门面——名为 "redigo:main" 的 *cache.Cache bean。
    Cache *cache.Cache `autowire:"redigo:main"`
}

func init() {
    gs.Provide(func(s *Service) gs.Init {
        return func(ctx context.Context) {
            // 在 Init 里注册拦截器（趁池还没大流量发放连接）；
            // 先注册的 = 最外层。
            s.Main.Use(func(next StarterRedigo.CommandHandler) StarterRedigo.CommandHandler {
                return func(ctx context.Context, cmd string, args []interface{}) (interface{}, error) {
                    if cmd == "GET" && args[0] == "local:skip" {
                        return "served-locally", nil // 短路：不开 span、不占熔断配额
                    }
                    return next(ctx, cmd, args)
                }
            })
        }
    })

    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            // 标准的 borrow/Do 模式。
            c := s.Main
            defer func() { _ = c.Close() }()
            if _, err := redis.String(c.(*StarterRedigo.Conn).DoContext(ctx, "SET", "key", "value")); err != nil {
                panic(err)
            }
            _ = s.Cache.Set(ctx, "user:1", "demo", time.Minute)
        }
    })
}
```

**conf/app.properties**：

```properties
# --- main 池：静态地址 + fail-fast 拨号检查 -----------------------------------
spring.redis.main.backend=redigo
spring.redis.main.addr=127.0.0.1:6379
spring.redis.main.ping=true
spring.redis.main.pool-size=20
spring.redis.main.conn-max-lifetime=2m

# --- 发现池：addr 被忽略，每次拨号动态选端点 ----------------------------------
spring.redis.discovery.backend=redigo
spring.redis.discovery.service-name=redis-cluster
spring.redis.discovery.conn-max-lifetime=30s

# --- 观测 -----------------------------------------------------------------
# span + 时延指标 + 访问日志为内置且无条件；未导入 starter-otel 时均为 no-op。

# --- 健康 -------------------------------------------------------------------
# 默认 true；设 false 可让非关键缓存不卷入聚合健康
spring.redis.main.health=true

# --- actuator + otel ----------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.metrics.exporter=prometheus
```

**验证**：

```bash
docker run -d -p 6379:6379 redis
go run .                          # 地址错误时 ping 让启动失败
curl -s :9370/readyz              # components 含 redigo:main、redigo:discovery
redis-cli GET key                 # "value"——经洋葱模型写入
redis-cli GET user:1              # 经 cache 门面写入的 JSON
grep _app_redigo_access app.log   # 每次 Do 一条访问记录
```

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-redigo
  └─ 任一 spring.redis.* key 存在时 gs.Module(OnProperty("spring.redis")) 触发
        └─ conf.BindByBackend("${spring.redis}", "redigo") → 每个 backend=redigo 的 <name> 一份 Config
              ├─ Provide(newClient).Name(<name>).Destroy((*gredis.Client).Close)
              │    ctor 参数：ContextProvider、Config（IndexArg 1）
              └─ health 时 → Provide 名为 "redigo:<name>" 的 health.Indicator

gs.Run()
  ├─ 构造 newClient [starter.go]：RequireAny(addr|service-name) → 查 driver
  │   → d.CreateClient(ctx, name, c, center)（= NewClient）：TLS 构建 → discovery resolver →
  │     loadbalance 链（其 Picker 注入 executor 的寻址层）→ connpool.Pool
  │     → 构造期即应用治理：resilience executor + 每轮寻址
  │   → HealthCheck 启动探测（仅 ping=true 时），在装配完成之后 [starter.go]
  │   注意：没有独立 InitMethod，且此后不再对池做任何补挂 [pool.go]
  ├─ 你的 bean Init 可调用 Use（自此之后发出的命令生效）
  └─ SIGTERM → （*gredis.Client）.Close：connpool.Close → exec.Close [pool.go]
```

一次 `Pool.Close` 同时拆掉连接池与 executor；新鲜度存在 discovery 后端内部，
没有每池的 watch 可泄漏 [pool.go]。

### 2.2 命令洋葱 —— 每条命令折叠一次

`Client.Do` 每条命令走治理链。链在构造期组合、`Use` 追加后重织
（`Client.Get` 从最内层折起，因此第一层最终在最外）：

```
用户拦截器（先注册的在外）
  → 声明层（把命令的语义身份挂到 ctx 上）
    → resilience executor（熔断/限流/重试/超时）
      → 每轮寻址（选端点、排除已失败端点）［在重试循环内］
        → 为选中的端点取池化连接 → 内层 Do → Redis
```

理由（源码注释 [pool.go:205-211]、[conn.go:44-53]）：

- **用户拦截器最外**：一层可以**不开 span、不占熔断配额**地短路，可以改写 ctx/cmd/args，
  也可以只观察结果。想让命令计入统计的观察型层必须调 `next`。
- **span 在 executor 之外**：一次 Execute——含策略驱动的全部重试——共用一个 span 和
  一条访问日志。
- **executor 最内**：由它派生每次尝试的 context，守在真实网络调用前。其寻址层为
  **每一轮**选端点——重试即重选，排除本次调用已失败的端点——并把该轮结果恰一次地
  回写给负载均衡的 tracker。

链按命令从池的实时状态读取，`Use` 注册后发出的命令即刻生效——
不存在"旧连接带旧链"的窗口。

### 2.3 一条命令逐层走读：命中场景的 `Do(ctx, "GET", "key")`

1. 你的拦截器（若有）先跑；可改写或短路。
2. 声明层把命令的语义身份挂到 ctx：span 名为 `GET`，标签 `db.system`/`db.operation`，参数摘要
   `GET key` 作为 `db.statement`（只记命令+首个参数——值永不入日志；截断到 512 字节 [observe.go]）。
   key 只走 span/日志、永不进指标标签，因为它无界。ctx 是**调用方**的 context，span 因此挂到请求
   trace 上，timeout 也能打断调用。
3. resilience 层向 executor（service 标签 `redigo:<地址或服务名>`，按池
   [pool.go:190]）申请许可；可重试失败会重新驱动内层调用。
4. 内层 `Do` 读写 Redis；命中返回 bulk string。
5. `redis.ErrNil`（miss）经 nil-as-success 谓词判为成功 [conn.go:201-204]——
   **miss 永不触发熔断**。
6. resilience 层发射：span 结束，`db.client.operation.duration`（整次调用）与 `db.client.attempt.duration`
   （每次尝试）记录，访问日志（tag `_app_redigo_access`）带时延/状态输出。

`Do` / `DoContext-with-timeout` 不带 context：它们的 span 是根 span，timeout 打不断——
两者任一要紧就用带 ctx 的入口。pipeline：`Send` 入队、`Flush` 将整队作为一次治理调用执行（一轮、一个 peer、一个 span）、`Receive` 按序弹出回复；整批是非幂等命令时勿声明重试。

### 2.4 一条池化连接的生命周期

```
client.Do（你的代码）—— 不持连接
  └→ 每条命令：链 → 寻址为本轮选端点
       └→ connpool.Acquire(peer.Addr)：该端点有空闲连接？复用
            └─ 否则拨号（凭据/TLS/SELECT db）；失败带 ConnectError 标记
       └→ 执行命令 → 归还（park）或丢弃（失败）
  └→ conn.Close()：no-op —— 命令之间不持连接
停机：Pool.Close() —— 连接池，然后是 executor
```

`pool-size` 是每**端点**的 MaxActive（N 个端点最多 N×pool-size 连接）；某端点预算耗尽时
借连接方按其 context 的时限等待——请相应设置。pipeline 整批的执行点是 `Flush`（无 ctx，span 为根）。原
pipeline 整批一次执行，队列缓存在 Conn 上（见 [client.go] 的 `Send`/`Flush`/`Receive`）。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.redis.<name>.` 下。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `backend` | string | — | **必填。** 只有 `redigo` 会被本 starter 认领。 | 缺失或填其它 backend → 条目不被认领。 |
| `driver` | string | — | 指定装配本实例池的 `Driver` bean 名。留空则取 `spring.redigo.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 | 指定 bean 不存在 → 启动失败。 |
| `spring.redigo.default-driver` | string | — | 族级键，放在本实现自己的前缀下，与共享的 `spring.redis` 表隔离（不占任何实例名）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。 |
| `addr` | string | — | 静态目标。⚠ `addr` / `service-name` 至少其一（RequireAny [starter.go:111]）。 | 都缺 → 启动报错；都配 → service-name 生效，addr 被忽略。 |
| `service-name` | string | — | 经发现解析地址；`addr` 只作标签。每次拨号选端点 + conn-max-lifetime 回收。 | 后端未注册 → 启动报错。 |
| `scheme` | string | — | 把发现端点收窄到单一 scheme。仅 service-name 时生效。 | — |
| `discovery` | string | — | 用哪个发现后端。driver 自行解析：`center.Discovery().Get(c.Discovery)`。没有家族级回退：条目自己命名后端。 | service-name 已设但未配置或名字无对应 bean → 启动报错。 |
| `password` / `username` | string | — | 拨号认证；username 非空才附加 [pool.go:94-96]。 | 配错 → 首次拨号（或 ping）失败。 |
| `db` | int | 0 | 每条新连接执行 `SELECT`（仅非 0 时）[pool.go:125-131]。 | 越界 → 拨号失败。 |
| `pool-size` | int | 10 | 每**端点**的 MaxActive（N 个端点最多 N×pool-size 连接）。 | 过小 → 时延而非报错。 |
| `max-idle` | int | 5 | MaxIdle。 | 大于 pool-size 无意义。 |
| `conn-max-lifetime` | duration | 2m | MaxConnLifetime；较短值利于发现流量切换。 | 很大 + discovery → 老端点滞留。 |
| `tls.*` | group | off | 客户端 TLS；key 与 starter-redigo 对齐。 | 配一半 → tls.Build 启动报错。 |
| `ping` | bool | false | 可选启动探测：[HealthCheck] 拨一条裸连接并 PING [health.go:35-48]。⚠ 默认关——池是惰性的，坏地址要到首条命令才暴露。 | 期待 fail-fast 却没开 → 启动"成功"，首个请求失败。 |
| `health` | bool | true | 注册 `redigo:<name>` 指示器；false 让池不卷入聚合健康。 | false → readiness 静默漏掉该池。 |

> 连接、读、写的上界由治理层给（实例上的 `timeout` / `connect-timeout`），不是池的旋钮。`connect-timeout` 覆盖**整个建连过程**——取池槽位、TCP 拨号、TLS 握手、AUTH/SELECT 初始化——因为用户理解的"建连"就是"拿到一个能用的连接"；驱动只保留传输地板（3s 读/写），受治理 deadline 覆盖。

**扩展点**：

- `Pool.Use(...CommandInterceptor)` —— 上述每命令洋葱；先注册在外；
  传 nil 拦截器直接 panic。
- `Driver` **bean** —— 池装配扩展点。redigo 把 ${spring.redis} 下每个条目按名选中的 Driver 注入到该池。
  启动器无条件注册内置 `DefaultDriver`——用户 Driver bean 不覆盖任何东西，两者并存。提供构造函数返回
  `StarterRedigo.Driver` 的 bean 并给它命名即可（`gs.Provide(func() StarterRedigo.Driver {...}).Name("corp")`；
  examples/load/wiring_test.go 的 `AnotherRedisDriver` 演示"委托+定制"形态）。两种定制形态见
  [driver.go](driver.go)：ADD（调 `NewClient` 后经其公开 API 定制 Pool）或 REPLACE（仍经 `NewClient`
  返回、完全自管装配）。因 driver 是 bean，公司 driver 可在装配期注入自己配置文件绑定的输入。每个条目按名
  选择自己的 Driver：`spring.redis.<name>.driver = <bean 名>`。留空则继承 `spring.redigo.default-driver`
（族级键，写一次作用于全部条目——公司基线里"我们的 redigo 全走同一个 driver"的写法）；它也留空则取容器中
唯一的 `Driver` bean，仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 之后两处皆空即启动报错
（两个候选）——给 bean 命名，写一次 `default-driver`，或只在要经它构建的实例上写 `driver`。指定的 bean 不存在则启动失败。模块注册自己的实现，配置决定用哪一个。

---

## 4. 验证与故障演练

### 4.1 经 actuator 验证健康

```bash
curl -s :9370/readyz            # redigo:main 执行 HealthCheck（拨一条裸连接并 PING）[`health.go`]
docker stop <redis>; curl -s :9370/readyz   # 503
```

### 4.2 验证访问日志与 span

```bash
redis-cli SET probe 1
grep _app_redigo_access app.log | tail -1
# op=set status ok duration=...；detailed 级别可见 "GET probe"
curl -s :9370/metrics | grep -E 'redigo|db.client'   # 时延直方图 + 在途 gauge
```

### 4.3 验证发现地址回收

用 `discovery` 实例（`service-name` + `conn-max-lifetime=30s`），迁移/扩缩后端 Redis；
`Stats()`（ActiveCount/IdleCount）显示 30s 内连接回收到新端点——无需重启、无需重建客户端。

池的策略归治理管，不是写死的：它挂着 suspension tracker，并在
`lbMgr.Chain(resolver, label)` 调用时注册到 `redigo:<service-name|addr>`
（注入的 `*loadbalance.Manager` bean），所以该
label 命中的 `spring.governance.client.loadbalance.services[N].balancer` /
`request-failures` / `suspend-for` 会**整条重建**——下一次拨号在全新的 balancer 与
suspension tracker 上走新策略。dialer 把拨号
结果喂给 `Complete`，所以 `request-failures` 摘的是**反复连不上**的实例；单条命令的失败归
resilience executor 管。直连（只配 `addr`）的池没有候选集，这些 key 对它无效。详见
`cloud/governance/README.md` §3.1。

### 4.4 验证缓存抽象接线

```go
_ = s.Cache.Set(ctx, "k", "v", time.Minute)
v, _ := redis.String(client.(*StarterRedigo.Conn).Do("GET", "k"))  // 读到 JSON 形态
```

门面 miss 返回 `cache.ErrMiss`；裸 Do 返回 `redis.ErrNil`——边界做了映射
（this package's bytecache.go）。

### 4.5 拦截器短路演练

命中拦截器的 key（§1 的 `GET local:skip`）：直接返回应答，且**没有**新增
`_app_redigo_access` 行、不占熔断配额——证明用户层在两者之外。改调 `next` 则恢复完整插桩。

### 4.6 ping 演练

`ping=true` + 错误 `addr`：启动报 "redis: startup ping failed"。设为 false：
启动成功而首条命令失败——这正是该 key 控制的取舍。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 启动正常，首条命令 "connection refused" | 池惰性；`ping` 关着 | 开 `ping=true` 获得 fail-fast。 |
| 启动报 "redis: startup ping failed" | 地址/认证/TLS/发现不通 | 它拨一条裸连接；修连通性。 |
| 启动报 "one of addr/service-name required" | 两个 key 都没配 | 恰好配一个。 |
| 拦截器不生效 | 注册晚于连接拨出 | 流量前来 bean Init 里注册 [pool.go:151-157]。 |
| span 没挂到请求 trace | 用了 `Do`/`DoContext-with-timeout`（根 span） | 改 `DoContext` [conn.go:74-79]。 |
| 完全没有 span/指标/日志 | 未导入 starter-otel | 导入 starter-otel 安装 provider。 |
| 时延尖刺但无报错 | 池耗尽 + `Wait:true` | 调大 `pool-size`；盯 Stats()。 |
| 自定义 driver 的池没有插桩 | driver 返回了裸池 | 用 NewClient 装配返回包装 Client；newClient 只回填 cfg [starter.go:95-99]。 |
| 怀疑 miss 触发熔断 | 不会——ErrNil 判为成功 | 找真实失败。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 实例 17 个 + tls 组 |
| 其中必填 | 1（`addr` 或 `service-name`） |
| quickstart 前置外部依赖 | 1（Redis） |
| "注意/坑" 条数 | 6 |

设计嫌疑清单：~~`startup-ping` 此处可选而 starter-redigo 无条件执行~~（已修：启动探测由 `ping` 键控制，默认 false）；
客户端直接暴露 `Do`，无需类型断言。
