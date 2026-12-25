# starter-redigo 使用指南

`starter-redigo` 把 [redigo](https://github.com/gomodule/redigo)（`gomodule/redigo`）的连接池接入 Go-Spring：配置文件里每个 `${spring.redis.<name>}` 条目就是一个连接池 bean，注入即用。它在自有连接池（`connpool`，按端点分子池）之上叠了三层横切能力——**可观测**（trace/metric/log）、**弹性**（限流/熔断/重试/超时）与**寻址**（每轮选端点、重试换点、失败摘除），并对每条命令自动生效。

> 本文面向实际使用：配置怎么写、类型怎么注入、扩展点在哪。内部实现细节见源码注释。

---

## 目录

- [一、核心概念：三个自定义类型](#一核心概念三个自定义类型)
- [二、快速开始](#二快速开始)
- [三、配置项参考](#三配置项参考)
- [四、多实例](#四多实例)
- [五、Resilience（限流 / 熔断 / 重试 / 超时）](#五resilience限流--熔断--重试--超时)
- [六、Observability（trace / metric / 访问日志）](#六observabilitytrace--metric--访问日志)
- [七、扩展：自定义 Driver](#七扩展自定义-driver)
- [八、扩展：per-command 钩子（CommandInterceptor）](#八扩展per-command-钩子commandinterceptor)
- [九、关闭内置功能](#九关闭内置功能)
- [十、服务发现](#十服务发现)
- [十一、作为缓存使用（cache.Cache bean）](#十一作为缓存使用cachecache-bean)
- [十二、健康检查与连接池监控](#十二健康检查与连接池监控)
- [十三、TLS](#十三tls)
- [十四、为什么只保留 redigo driver](#十四为什么只保留-redigo-driver)

---

## 一、核心概念：三个自定义类型

理解这三个类型，就理解了整个 starter：

| 类型 | 是什么 | 你需要知道什么 |
|---|---|---|
| **`Pool`** | 治理连接池 bean | 你注入的就是它。`Get()` 交出虚拟 `*Conn`（每条命令走 用户拦截器→声明→resilience→每轮寻址→取连接 的完整链）；`Stats()` 报实时账目，`Close()` 一并拆掉连接池与 executor。每个 `${spring.redis.<name>}` 条目产出一个 `*Pool` bean，名字是 `<name>`。 |
| **`Conn`** | `redis.Conn` 的插桩包装 | `pool.Get()` 拿到的连接其实是 `*Conn`。它对每条命令（`Do` / `DoContext` / `DoWithTimeout`）自动套上 trace span、metric、访问日志，并在开启 resilience 时套上执行器。**对调用方完全透明**——你照常用 redigo 的 `conn.Do(...)`，插桩在背后发生。 |
| **`Driver`** | 创建连接池的扩展接口 | 默认实现 `DefaultDriver` 无条件注册，满足绝大多数场景。需要自定义拨号逻辑（公司内部寻址、特殊鉴权、代理…）时实现它、作为**具名** Driver bean 提供并在实例上用 `driver` 键选用（内置实现不会被覆盖），详见[第七节](#七扩展自定义-driver)。 |

---

## 二、快速开始

### 1. 引入包（副作用导入）

```go
import _ "go-spring.org/starter-redigo"
```

`init()` 会在导入时完成所有注册。[自定义 Driver](#七扩展自定义-driver) 走具名容器 bean，不需要非空导入。

### 2. 配置一个实例

`examples/load/wiring_test.go/conf/app.properties`：

```properties
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379
```

`cache` 是你给这个实例起的名字（任意），下面所有 `spring.redis.cache.*` 都属于它。

### 3. 注入并使用

```go
import (
    "github.com/gomodule/redigo/redis"
    "go-spring.org/starter-redigo"
)

type Service struct {
    Redis *StarterRedigo.Pool `autowire:"cache"` // 按名字注入第 2 步的实例
}
```

```go
// 用法和原生 redigo 完全一致：借连接 → 执行命令 → 还连接
conn := s.Redis.Get()
defer func() { _ = conn.Close() }()

v, err := redis.String(conn.Do("GET", "key"))   // GET
_, err = conn.Do("SET", "key", "value")         // SET
n, err := redis.Int(conn.Do("INCR", "counter")) // INCR
```

> ⚠️ 注意：redigo 没有 `redis.Client` 这种东西。这里始终是「池里借连接 → `conn.Do(...)` → 还连接」。

### 4. 运行

完整可运行示例见 [examples/load/wiring_test.go/main.go](examples/load/wiring_test.go/main.go)（覆盖 SET/GET/INCR/EXPIRE/TTL、服务发现、健康检查、连接池监控），配套 `docker-compose.yml` 起一个 Redis。

---

## 三、配置项参考

所有键挂在 `spring.redis.<name>.*` 下（`<name>` 是实例名）。

### 连接

| 键 | 默认值 | 说明 |
|---|---|---|
| `addr` | _空_ | Redis 地址，如 `127.0.0.1:6379`。`addr` 与 `service-name` 至少填一个。 |
| `password` | _空_ | 密码。 |
| `username` | _空_ | ACL 用户名（Redis 6+）。 |
| `db` | `0` | 数据库编号。 |
| `tls.*` | — | TLS 配置，见[第十三节](#十三tls)。 |

### 连接池

| 键 | 默认值 | 说明 |
|---|---|---|
| `pool-size` | `10` | 池最大活跃连接数（`MaxActive`）。 |
| `max-idle` | `5` | 最大空闲连接数（`MaxIdle`）。 |
| `conn-max-lifetime` | `2m` | 单连接最长复用时间。**开服务发现时建议保持较短**，让池内连接平滑切到新地址而无需重建池。 |

> 连接/读/写的上界由治理层（`timeout` / `connect-timeout`）决定；`connect-timeout` 覆盖**整个建连过程**（取池槽位 → TCP 拨号 → TLS 握手 → AUTH/SELECT 初始化），驱动只保留 3s 读写的传输地板。

### 发现 / 驱动 / 启动

| 键 | 默认值 | 说明 |
|---|---|---|
| `service-name` | _空_ | 填了就走[服务发现](#十服务发现)，`addr` 被忽略。 |
| `scheme` | _空_ | 发现时按传输 scheme 过滤（如 `tls`）。仅 `service-name` 非空时有效。 |
| `discovery` | — | 选哪个 discovery bean，值为 `spring.discovery.<name>` 下注册中心条目的名字（如 `main`）。仅 `service-name` 非空时有效；未配置即无后端。 |
| `driver` | _空_ | 选哪个[Driver](#七扩展自定义-driver) bean（按名）。留空 = 容器中唯一的 Driver bean，仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 Driver 后必须写明。 |
| `ping` | `false` | 启动期 `HealthCheck` 拨一条连接 `PING`，地址错/不可达时启动即失败（fail-fast），而非等到首次请求。redigo 池是惰性拨号的，建议生产打开。 |

> **resilience 是全局键**（`resilience.*`，见[第五节](#五resilience限流--熔断--重试--超时)）。声明层内置无条件（未装 starter-otel 时空操作）；health 可按实例关闭，见[第九节](#九关闭内置功能)（`health`）。

---

## 四、多实例

`spring.redis` 是个 map，每个条目一个独立池，按名字注入。前缀是能力（调用方注入中性的
cloud/redis Client），所以每个条目用 `backend=redigo` 声明实现；没有家族级 `default`
桶，每个条目完整配置：

```properties
spring.redis.cache.backend=redigo
spring.redis.cache.addr=127.0.0.1:6379
spring.redis.session.backend=redigo
spring.redis.session.addr=10.0.0.2:6379
spring.redis.session.db=1
```

```go
type Service struct {
    Cache   *StarterRedigo.Pool `autowire:"cache"`
    Session *StarterRedigo.Pool `autowire:"session"`
}
```

每个实例还会自动得到一个[健康指标](#十二健康检查与连接池监控)，名字是 `redigo:<name>`。

---

## 五、Resilience（限流 / 熔断 / 重试 / 超时）

> ⭐ **关键**：resilience 配置是**全局顶层**键 `resilience.*`（没有 `spring.` 前缀，也没有实例名前缀）。同一套 `resilience.*` 驱动**所有** client starter（redigo、gorm、bigcache……），不是每个 Redis 实例单独配。

### 开启与基本项

```properties
resilience.enabled=true       # 总开关，默认 false（关闭则命令直连，零开销）
resilience.driver=default     # 后端驱动，default 或 sentinel
```

### 各能力开关（均为可选，0/空 = 关闭该项）

| 键 | 说明 |
|---|---|
| `resilience.rate-limit` | 限流：每秒最大请求数（0=不限）。超限返回 `ErrRateLimited`。 |
| `resilience.burst` | 瞬时允许超过 rate-limit 的额度（0=驱动默认）。 |
| `resilience.error-threshold` | 熔断：连续失败几次跳闸（consecutive 策略）。 |
| `resilience.open-duration` | 熔断打开持续多久后放一次试探。 |
| `resilience.breaker-strategy` | 熔断计数策略：`consecutive`（默认）或 `error-rate`。 |
| `resilience.error-rate-threshold` | error-rate 策略下的失败率阈值 (0,1]。 |
| `resilience.min-requests` | error-rate 策略下窗口内最少样本数。 |
| `resilience.breaker-window` | error-rate 策略的滚动窗口（默认 1s）。 |
| `resilience.max-retries` | 重试：首次失败后额外重试次数。 |
| `resilience.initial-interval` | 退避：首次重试前等待（0=不退避）。 |
| `resilience.multiplier` | 退避增长因子（0/1=固定间隔）。 |
| `resilience.max-interval` | 退避上限。 |
| `resilience.randomization-factor` | 抖动比例 [0,1)。 |
| `resilience.timeout` | 整通调用的墙钟上限（含所有重试与退避）；重试各轮共用它。 |

### 几个要记住的语义

- **热更新**：`resilience.*` 是 `gs.Dync` 绑定，配置文件改了**无需重启**即生效（试一次：把 `rate-limit` 调小，立刻就能看到请求被拒）。
- **`redis.ErrNil`（缓存未命中）算成功**，不会触发熔断/重试——和 gorm 的 `ErrRecordNotFound` 同理。
- **被拒（限流/熔断打开/舱满）原样上抛**：你会拿到 `ErrRateLimited` / `ErrCircuitOpen` / `ErrBulkheadFull`。
- **资源粒度**：限流器/熔断器按 Redis 实例隔离（不是按命令），key 优先取 `service-name`，回退到 `addr`。
- **timeout 只对 `DoContext` 生效**：redigo 的 `Do`/`DoWithTimeout` 不接受 context，执行器的 timeout 打不断它们。需要超时保护时优先用 `redis.DoContext(conn, ctx, ...)`。

  ```go
  reply, err := redis.DoContext(conn, ctx, "GET", "key")
  ```

---

## 六、Observability（trace / metric / 访问日志）

观测层由 starter **内置且无条件生效**：未导入 starter-otel 时 trace/metric 自动是空操作，导入后自动搭上 starter-otel 装的全局
TracerProvider/MeterProvider（`spring.observability.*` 管理 exporter、采样率、服务名）。

- 每条命令一个 client span（`db.system`/`db.operation`/`db.statement` 属性）+ call 级 `db.client.operation.duration` 与 attempt 级 `db.client.attempt.duration` 直方图。信号由 resilience 层发射，本 starter 只声明命令的语义身份。
- 访问日志走项目 `log` 包（tag `_app_redigo_access`）：错误 → Warn；带参数的成功 → Debug（惰性求值）；其余成功 → Info。
- 日志只记命令名 + 第一个参数（通常是 key），**不记 value**（可能敏感或很大），且截断到 512 字节。
- 健康探测的 `PING` 整体静默（span+metric+log 一起跳过），避免刷屏。

可运行示例参考 `starter-bigcache/example-cloudnative`。

---

## 七、扩展：自定义 Driver

当默认拨号逻辑不够用（公司内部寻址、特殊鉴权、代理、连接级 hack……），实现 `Driver` 接口：

```go
type Driver interface {
    CreateClient(ctx context.Context, name string, config Config, center *outbound.Runtime) (*Pool, error)
}
```

### 提供与选用

```go
import StarterRedigo "go-spring.org/starter-redigo"

func init() {
    // 容器 bean：构造函数返回 Driver 接口即可，必须命名
    gs.Provide(func() StarterRedigo.Driver { return MyDriver{} }).Name("corp")
}
```

```properties
spring.redis.<name>.driver=corp
```

启动器无条件注册内置 `DefaultDriver`，用户自己的 Driver bean 与它并存、不覆盖它。模块注册实现，
配置决定用哪一个：每个实例用 `spring.redis.<name>.driver = <bean 名>` 选择 Driver。留空表示容器中
唯一的 Driver bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 Driver 之后，留空即启动
报错（两个候选），须给 bean 命名并在每个要经它构建的实例上写 `driver`。指定的 bean 不存在则启动失败。

### teardown（关闭语义）

`DefaultDriver` 经 `NewPool` 返回的 `*Pool` 自带 `Close()`，是随池一起释放的 teardown：

- discovery 不再为 teardown 贡献任何东西：loader 无资源、无后台 watch、无 `Stop`，
  新鲜度在后端内部（`pool.go:150-152`）。
- 你的 driver 没有额外资源时，`Pool.Close` 只需关底层连接池即可，无需（也无法）再停什么
  discovery 后台任务。

`(*Pool).Destroy`（gs 销毁时自动调用，`starter.go:155`）会先关执行器、再关底层 redis 池。

### 最小示例

```go
type MyDriver struct{}

func (MyDriver) CreateClient(ctx context.Context, name string, config StarterRedigo.Config, center *outbound.Runtime) (*StarterRedigo.Pool, error) {
    // 复用标准装配，再按需定制（如 Use）；center 在 NewPool 内部应用。
    return StarterRedigo.NewPool(ctx, config, center)
}
```

> 完整可运行示例见 [examples/load/wiring_test.go/main.go](examples/load/wiring_test.go/main.go) 里的 `AnotherRedisDriver`。

---

## 八、扩展：per-command 钩子（CommandInterceptor）

想对**单条命令**做自定义处理——本地缓存命中就短路、命令 deny-list、改写参数、按命令埋点——给池注册一个 `CommandInterceptor`：

```go
type CommandHandler func(ctx context.Context, cmd string, args []interface{}) (reply interface{}, err error)
type CommandInterceptor func(next CommandHandler) CommandHandler
```

它是 **洋葱型**（与 grpc Interceptor 同形）：`next` 是内层路径（其余用户拦截器 → observe span → resilience executor → 真正的 Redis 调用）。调一次 `next` 命令才到 Redis；**不调就短路**。

### 注册（按池，在 bean Init 里）

```go
gs.Provide(func(s *Service) gs.Init {
    return func(ctx context.Context) {
        s.Main.Use(func(next StarterRedigo.CommandHandler) StarterRedigo.CommandHandler {
            return func(ctx context.Context, cmd string, args []interface{}) (interface{}, error) {
                // 例 1：本地缓存短路 GET，不打扰 Redis、不消耗熔断配额、不发 span
                if cmd == "GET" {
                    if v, ok := localCache.Get(args[0]); ok {
                        return v, nil // 不调 next
                    }
                }
                // 例 2：其余命令照走，顺带记一笔
                return next(ctx, cmd, args)
            }
        })
    }
})
```

### 要记住的语义

- **作用域是单池**：`Use` 注册到**这一个**池，可注册多条（先注册的在外层），不同池各自独立。请在流量到来前的 bean Init 里注册——折叠发生在每次拨号时，之后注册的只影响之后拨出的连接。
- **钩子在最外层**：在 observe span 和 resilience executor **之前**。所以短路时**不发 span、不消耗限流/熔断配额**——本地命中不该被记成一次 Redis 调用。想让命令计入熔断的观察型钩子，必须调 `next`。
- **`next` 返回的错误**：`redis.ErrNil`（未命中）、`ErrRateLimited`/`ErrCircuitOpen`/`ErrBulkheadFull` 都会原样回到钩子，你可以翻译或吞掉。
- **不注册零开销**：没注册时 `Conn` 直接走内置路径，无额外间接调用。

---

## 九、关闭内置功能

内置功能各自带开关，按实例（配置）控制。下表 `spring.redis.<name>.*` 下的键：

| 内置功能 | 开关键 | 默认 | 关掉的效果 |
|---|---|---|---|
| **health 指标** | `health` | `true` | 不注册 `redigo:<name>` 健康指标，不进聚合健康。 |
| **resilience** | `resilience.enabled`（全局） | `false` | 本就 opt-in；不开启则命令直连。见[第五节](#五resilience限流--熔断--重试--超时)。 |
| **ping** | `ping` | `false` | 本就 opt-in；不开启则惰性拨号。 |

```properties
# 某个非关键缓存池：不进聚合健康
spring.redis.softcache.backend=redigo
spring.redis.softcache.addr=10.0.0.5:6379
spring.redis.softcache.health=false
```

> 缓存抽象 bean（名为 `redigo:<实例名>` 的 `*cache.Cache`）是惰性的：无人注入就不实例化，无配置开关。

---

## 十、服务发现

填 `service-name` 即走服务发现，`addr` 被忽略：

```properties
spring.redis.cache.backend=redigo
spring.redis.cache.service-name=redis-cluster
spring.redis.cache.discovery=main   # 可选，discovery bean 名，即 spring.discovery.<name> 的 <name>；未配置即无后端
spring.redis.cache.scheme=tls          # 可选，按 scheme 过滤端点
spring.redis.cache.conn-max-lifetime=30s  # 建议调短，平滑切址
```

工作方式：

- driver 用注入的 center 解析 `redis-cluster` 的存活端点（`center.Discovery().Get(c.Discovery)`）；新鲜度在后端内部，无后台 watch。
- 连接池**每次新建连接**时 `Pick()` 一个存活实例拨过去；配合较短的 `conn-max-lifetime`，池内连接会逐步换到更新后的地址，**无需重建池**。
- loader 无资源、无 `Stop`——`Pool.Close` 只需关 resilience executor + 底层 redis 池，无需停任何 watch（`pool.go:150-152`）。
- **mesh 模式**（`GS_MESH_MODE=on`）下，发现被整个跳过——sidecar 接管发现+LB，池直接拨配置的 `addr`（服务的稳定 mesh 地址）。

注册 discovery bean 的示例（一个名为 `default` 的静态后端，客户端写 `discovery=default`）见 [examples/load/wiring_test.go/discovery.go](examples/load/wiring_test.go/discovery.go)。

---

## 十一、作为缓存使用（cache.Cache bean）

每个 redigo 实例（连接池）都会另提供一个 `cache.Cache` bean（基于 `bytecache` 子包，GET/SET/DEL 走 `redis.DoContext`），bean 名为 `redigo:<实例名>`：

```go
import "go-spring.org/cloud/cache"

type Service struct {
    // 名为 cache 的 redigo 实例上的带类型缓存门面
    KV *cache.Cache `autowire:"redigo:cache"`
}
```

无人注入该 bean 则不实例化，因此没有配置开关。

---

## 十二、健康检查与连接池监控

### 自动健康指标

每个实例自动注册一个 `health.Indicator`，名字 `redigo:<name>`：`HealthCheck` 拨一条裸连接 `PING`，成功即 UP。配合 actuator 聚合：

```properties
spring.actuator.enabled=true
spring.actuator.addr=:9370
# /healthz 聚合所有指标；/readyz 含 readiness
```

### 连接池运行时计数

`Pool.Stats()` 报告连接池实时账目（持有/空闲/端点数）：

```go
stats := s.Redis.Stats()
fmt.Println("active:", stats.ActiveCount, "idle:", stats.IdleCount)
```

---

## 十三、TLS

字段布局与 `starter-redigo` 完全一致：

```properties
spring.redis.cache.backend=redigo
spring.redis.cache.tls.enabled=true
spring.redis.cache.tls.ca-file=/path/to/ca.pem
# 双向 TLS 再加：
spring.redis.cache.tls.cert-file=/path/to/client.pem
spring.redis.cache.tls.key-file=/path/to/client.key
spring.redis.cache.tls.server-name=redis.examples/load/wiring_test.go.com
# 仅自签测试用：
spring.redis.cache.tls.insecure-skip-verify=true
```

`tls.enabled=false`（默认）时走明文。

---

## 十四、为什么只保留 redigo driver

本仓库曾经同时提供 `starter-go-redis`（封装 `redis/go-redis`），现已整体移除，Redis 访问统一走 `starter-redigo`。

**一句话结论**：go-redis 的 `Client` 契约是「一个地址 + 一个池」，与本框架"逐轮选端点、按端点控制池"的治理契约不兼容；v9.17 起它的拨号路径还接管了调用方 ctx，使最后一种补救方式也失效。以下逐条给出证据（复核于 **go-redis v9.21.0**，版本边界见 14.2）。

### 14.1 事实一：`Client` 的地址维度在构造期被固定

要理解这一点，先区分两个 `Dialer`：

- **公开的** `Options.Dialer` 签名**有** `addr` 参数（`options.go`）；
- **池内部的** `pool.Options.Dialer` 签名**没有** `addr`（`func(ctx) (net.Conn, error)`），构造时地址被闭包写死：

  ```go
  return pool.NewConnPool(&pool.Options{
      Dialer: func(ctx context.Context) (net.Conn, error) {
          return dialer(ctx, opt.Network, opt.Addr)   // 公开 Dialer 收到的 addr 恒为 opt.Addr
      },
  ```

  所以即使在公开 Dialer 里覆写地址，也只是"这一条连接拨到了别处"，池本身并不知道。

- `internal/pool.Conn` 不记录自己连的是哪个地址；`popIdle()` 从空闲栈里取一条**任意**连接，没有"取一条去 X 的连接"的 API。
- 官方多地址能力（`ClusterClient` / `Ring`）的实现也是**每节点 / 每 shard 一个 client、一个池**，而不是一个大池管多地址。

而 `cloud/redis` 的治理模型要求在**每个 round** 选端点、重试换点、按端点限额并在统一出口统计连接池——这要求池本身有地址维度。我们自己的 `connpool.Pool` 有（`map[addr]*endpointPool`、`Acquire(ctx, addr)`）；go-redis 的池没有。把 per-request 寻址塞进单地址 client 的后果是：**新建连接可能拨到 A，空闲复用却把 A 的连接交给去 B 的命令**。

补充一个容易误解的点：**空闲复用串端点不是新问题**——`popIdle` 从来没有按地址过滤。旧版本只是"新建连接能拨对"，复用路径一直不区分端点；v9.17 只是把"新建连接拨对"这个最后的补救手段也移除了。

### 14.2 事实二：v9.17.0 起，拨号上下文被 vendor 接管

版本边界（同一份代码路径的演变）：

| 版本 | 新建连接的 ctx 来源 |
|---|---|
| v9.14.1 | `getConn(ctx) → newConn(ctx) → dialConn(ctx) → Dialer(ctx)`，调用方 ctx 原样透传 |
| **v9.17.0**（2025-11-19，PR #3518） | 改为排队建连：`queuedNewConn` 从 **`context.Background()`** 派生拨号 ctx |
| v9.19.0+ | 在此基础上又加了"`DialTimeout` 按每次尝试应用"（#3705/#3706），确认"背景拨号 + 池自己的 timeout"的方向 |
| v9.21.0（本次复核） | 同 v9.19 |

v9.17 的写法（简化）：

```go
// internal/pool/pool.go: queuedNewConn
dialCtx, cancel := context.WithCancel(context.Background())   // 只继承取消信号
w := &wantConn{ctx: dialCtx, ...}
go func(w *wantConn) {
    cn, err := p.newConn(w.getCtxForDial(), true)            // 拨号用的是 dialCtx
    ...
}(w)
```

`context.WithCancel(context.Background())` 只带取消信号：调用方的 **value 和 deadline 都不会进入拨号路径**。用自定义 Dialer 实测（v9.21.0）：

| 探针 | 结果 |
|---|---|
| Dialer 收到的 `addr` 参数 | 恒为 `opt.Addr` |
| 调用方放进 ctx 的 staged 端点 | 读不到（`false`） |
| 调用方 30s 预算下 Dialer 看到的 deadline | ≈5s（池自己的 `DialTimeout`，不是调用方的 30s） |

后果有两层：

1. 我们"把本轮端点塞进 ctx 交给 Dialer"（`connpool.WithDialAddr`）从 9.17 起失效；
2. 治理的 `ConnectTimeout`、乃至整次调用超时，都不再约束拨号——拨号只剩池的静态上限。

### 14.3 事实三：vendor 自带一套默认开启的治理，与我们的层重复

| vendor 能力 | 默认值 | 与我们的冲突 |
|---|---|---|
| `MaxRetries` 命令重试 | 3 次 | "治理重试是唯一重试"——当时必须 pin `MaxRetries=0` |
| `DialerRetries` 拨号重试 + backoff | **5 次** | 一次已失败的拨号会被重试放大——当时必须 pin `DialerRetries=1` |
| 连接排队 / FIFO / 状态机（9.17） | 开启 | 与 `connpool.Pool` 的取连接、上限、回收语义重叠 |
| maintenance-notification handoff | **ModeAuto（开启）** | `NewClient` 即创建 Manager 并启动 handoff worker 协程（`redis.go:1394`、`handoff_worker.go`）；我们不用，必须 pin `ModeDisabled` |
| `ContextTimeoutEnabled` | **false** | 所有 `WithReader/WithWriter` 都用 `c.context(ctx)`，false 时它就是 **`context.Background()`**（`redis.go:1030-1037`）——调用方 deadline 不会传给 socket 操作，只有 `ReadTimeout`/`WriteTimeout` 兜底；要治理超时真正生效必须 pin `true` |

结论：想让它与我们的 resilience/connpool/observe 共存，必须在**每个 client** 上逐个 pin 死这些开关；而默认值本身在升级中随时可能变化（9.17 就是例子），集成成本是持续的。

### 14.4 事实四：它的能力面我们实际用不到

- `cloud/redis` 已有 **203 个 typed 命令方法**（string/hash/list/set/zset/bitmap/geo/hll/key）与自有结果扫描（`Scan[T]` 兼容 `string`/`[]byte`/`int64`/`float64`/`[]any`）。go-redis 的 typed command 面（`Cmdable`）**没有被使用过**。
- 我们通过它实际只用到两件事：argv 的 RESP 编码与 reply 解码；两者由 `internal/proto` 实现。redigo 的 `conn.Do` 提供同样的编码/解码能力。第三个用途"连接池"恰是它不可控的部分。
- cluster / sentinel / pubsub / RESP3 / streams 不在治理路径上；本 starter 从一开始就把 sentinel/cluster 标为 scope 外。
- "只用它的协议层"同样做不到：`internal/proto` 与 `internal/pool` 都是 Go internal 包（外部模块不可导入）；`newConn` 未导出；`Client.Conn()` 只是从它自己的池里借一条粘性连接；`Pooler` 接口的方法签名全是 internal 类型（`*pool.Conn`、`pool.PoolHook`），外部模块**写不出实现**。

### 14.5 兼容性模型：公开 API 稳定 ≠ 行为契约稳定

go-redis 保持的是**公开 API** 兼容；9.17 改的是**语义**（建连 ctx 的来源），release notes 里只有一行 highlight。我们的集成点恰好全部落在语义层（拨号地址、拨号预算、池行为、后台 worker、观测钩子），因此对我们来说 minor 升级就是 breaking。只要保留依赖，每次升级都要重新验证这些隐含契约。

### 14.6 为什么不作为"可选 driver"保留

我们评估过"保留 `starter-go-redis` 给需要 cluster/sentinel 的用户"：

- 它仍然要跟随 vendor 的语义变化维护 contract test（否则"能编译但行为错"）；
- 仓库里同时存在两个 Redis driver，用户很容易按"功能多"选错那个不满足治理契约的；
- 真正需要 vendor 拓扑能力的团队，可以直接在自己的模块里基于 vendor 客户端构造 driver/终端，不必由框架替他们封装一个不受治理的 client。

因此选择**整体移除**，而不是降级为可选。

### 14.7 考虑过但否掉的替代方案

| 方案 | 为什么否掉 |
|---|---|
| 每个端点一个 vendor client | 池语义无法集中：总连接数、统一排队、统一 Stats/Close、端点回收都要在外层重搭；连接数 = N × PoolSize，且每个 client 还有一组默认 worker（除非逐个 pin）。本质仍是"N 个单地址池"。 |
| 反射 / unsafe 替换 `Client.connPool` | 字段未导出，且类型是 internal 的 `pool.Pooler`；其方法参数是 `*pool.Conn` 等 internal 类型，外部模块构造不出满足接口的值。即使硬写也依赖结构体布局，补丁升级即崩。 |
| fork / vendor go-redis 的 internal 包 | 维护成本高，等于自己养一个分支。 |
| 降级到 < 9.17 | 能恢复拨号 ctx 透传，但空闲复用串端点的问题仍在，且锁定旧版本不可持续。 |

### 14.8 代价、边界与迁移影响

**失去的能力**（均在本 starter 原本的 scope 之外）：

- 不再提供 cluster / sentinel / pubsub / RESP3 / streams 的原生支持。业务确需时，应直接基于 vendor 客户端自建 driver/终端，而不是把 per-request 寻址塞进一个按"单地址"设计的 client。

**迁移影响**（从 `starter-go-redis` 换到 `starter-redigo`）：

| 项 | 之前 | 现在 |
|---|---|---|
| 配置前缀 | `spring.go-redis.*` | `spring.redis.*` |
| 注入的客户端类型 | `*redis.Client`（vendor） | `*gredis.Client`（家族 client） |
| 代码里的调用 | vendor 方法（`client.Get(ctx,...)` 等） | 家族 typed 命令（`client.Get(ctx,...).Result()` 等）或 `NewCommand` |
| cache bean 名 | `go-redis:<name>` | `redigo:<name>` |
| health bean 名 | `redis:<name>` | `redigo:<name>` |

**间接依赖**：`go.mod` 里仍可能出现 `github.com/redis/go-redis`（asynq、go-zero 等第三方库自身引用），无法在不删除这些组件的前提下移除。

**不变的部分**：`Terminal` 契约、typed 命令面、治理链（超时/重试/熔断/限流/注错/发现/观测）、health/cache 注册、配置键形状。换掉的只是 driver 实现。

### 14.9 复核方法

以上结论可用一个小探针复现：用 `redis.NewClient` 配自定义 `Dialer`，在调用方 ctx 里放一个 value 并把 deadline 设为 30s，发一条 `PING`，在 Dialer 内打印收到的 `addr`、是否能读到该 value、以及看到的 deadline。v9.21.0 的结果即 14.2 的表格；把模块换成 v9.14.1 则 value 与 deadline 都能读到。
