# starter-bigcache 使用说明 — 参考手册

详细使用文档。概览见 [README](README_CN.md)。本文所有行为声明均已对照本 starter 的源码
（`starter.go`、`config.go`、`client.go`、`driver.go`、`bytecache.go`、`observe.go`）与自校验的
[examples/basic/](examples/basic/) 核对——抽查点以 `文件:行` 标注。**BigCache 自身的语义——分片、life-window
淘汰、内存硬顶、只存字节——见[官方 README](https://github.com/allegro/bigcache)**；本文只讲
go-spring 的增量：接线、配置绑定、信号词汇。

**激活条件**：任一 `spring.bigcache.<name>` 条目（`starter.go`）。
每个条目创建一个名为 `<name>` 的 `*StarterBigCache.Cache` bean。
纯进程内缓存：无外部依赖、无地址、无连接池、无 health indicator——没有可探测的连通性。

---

## 1. 完整工程示例

可运行的工程是 [examples/basic/](examples/basic/)；本节按顺序说明它的内容。

### 1.1 依赖

```bash
go get go-spring.org/starter-bigcache
```

**前置外部系统：无。** examples/basic/ 自包含；`examples/basic/check.sh` 运行它，任一断言失败即非零退出。

### 1.2 配置

复制 [examples/basic/conf/app.properties](examples/basic/conf/app.properties)——五个实例共用一次族级 driver 选择：

```properties
# driver.go 注册了一个 Driver bean，名为 "hook"；它自己拥有装配，从而能触达
# bigcache.Config.OnRemove。所有条目都走它，因此家族级选择键写一次，条目不再重复 driver=。
spring.bigcache.default-driver=hook

# HTTP handler 由 starter-http/server 的 "api" 条目提供，地址在这里声明而不是留给框架默认值。
spring.http.api.addr=127.0.0.1:9090

# hot：主力实例，较短的存活时长；其余旋钮用默认值（1024 分片、10m life-window、stats 开）。
spring.bigcache.hot.life-window=1m

# cold：较长的 life-window——BigCache 没有逐条目 TTL，第二个实例因此存在。
spring.bigcache.cold.life-window=30m

# cleaned / uncleaned：同一个 1s life-window，只有 clean-window 不同——
# 用来钉死"没有清理器时陈旧条目照样被返回"这一点。
spring.bigcache.cleaned.life-window=1s
spring.bigcache.cleaned.clean-window=100ms
spring.bigcache.uncleaned.life-window=1s
spring.bigcache.uncleaned.clean-window=0

# evict：极小且硬顶——写满 1MB 即触发淘汰，此时挂钩 driver 的 OnRemove 触发。
spring.bigcache.evict.shards=2
spring.bigcache.evict.life-window=1m
spring.bigcache.evict.clean-window=0
spring.bigcache.evict.max-entries-in-window=4096
spring.bigcache.evict.max-entry-size=1024
spring.bigcache.evict.hard-max-cache-size=1

# --- 健康 / 可观测 ----------------------------------------------------------
spring.actuator.addr=127.0.0.1:9370
spring.observability.service-name=bigcache-example
spring.observability.trace.exporter=stdout
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics
```

每个条目只写它需要的值，其余取默认值；没有家族级 default 共享桶。
`spring.bigcache.default-driver` 是族级选择键（实例不能叫 `default-driver`），不是共享值桶：
所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建，条目自己的 `driver` 可覆盖。

### 1.3 代码

```go
package main

import (
    "context"
    "errors"
    "fmt"
    "net/http"
    "time"

    "github.com/allegro/bigcache/v3"
    "go-spring.org/cloud/cache"
    "go-spring.org/cloud/smoke"
    "go-spring.org/spring/gs"
    StarterBigCache "go-spring.org/starter-bigcache"
    StarterHTTPServer "go-spring.org/starter-http/server"
)

// 注入 wrapper，每个已配置实例一个字段，按 bean 名匹配；原生 *bigcache.BigCache
// 不是 bean，在 starter 内保持私有。
type Service struct {
    Hot       *StarterBigCache.Cache `autowire:"hot"`
    Cold      *StarterBigCache.Cache `autowire:"cold"`
    Evict     *StarterBigCache.Cache `autowire:"evict"`
    Cleaned   *StarterBigCache.Cache `autowire:"cleaned"`
    Uncleaned *StarterBigCache.Cache `autowire:"uncleaned"`

    // 同一个 hot 实例经缓存抽象暴露为 bean "bigcache:hot"。
    Cache *cache.Cache `autowire:"bigcache:hot"`
}

// webMux 由 httpsvr.go 的 apiServer（Server bean "api"）挂到 net/http 服务器上。
var webMux *http.ServeMux

func init() {
    gs.Provide(func() StarterHTTPServer.Server { return apiServer{} }).Name("api")
}

func main() {
    svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

    mux := http.NewServeMux()
    webMux = mux
    mux.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
        s := svrBean.Interface().(*Service)
        v, err := s.Hot.Get(r.Context(), "key")
        if err != nil {
            _, _ = w.Write([]byte(err.Error()))
            return
        }
        _, _ = w.Write(v)
    })
    mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
        s := svrBean.Interface().(*Service)
        if err := s.Hot.Set(r.Context(), "key", []byte("value")); err != nil {
            _, _ = w.Write([]byte(err.Error()))
            return
        }
        _, _ = w.Write([]byte("OK"))
    })

    smoke.Run(runTest) // 自断言后退出；-manual 时保持服务运行
}

func runTest(ctx context.Context, ts *struct {
    Svc          *Service `autowire:""`
    Addr         string   `value:"${spring.http.api.addr}"`
    ActuatorAddr string   `value:"${spring.actuator.addr}"`
}) {
    s := ts.Svc

    // SET/GET 与 DELETE + miss。
    if _, err := s.Hot.Set(ctx, "key", []byte("value")); err != nil {
        smoke.Fail("SET failed: %v", err)
    }
    if v, err := s.Hot.Get(ctx, "key"); err != nil || string(v) != "value" {
        smoke.Fail("GET failed: err=%v, v=%q", err, v)
    }
    _ = s.Hot.Delete(ctx, "key")
    if _, err := s.Hot.Get(ctx, "key"); !errors.Is(err, bigcache.ErrEntryNotFound) {
        smoke.Fail("expected entry-not-found after delete, got err: %v", err)
    }

    // 实例之间互不可见。
    if err := s.Cold.Set(ctx, "only-cold", []byte("cold-value")); err != nil {
        smoke.Fail("cold SET failed: %v", err)
    }
    if _, err := s.Hot.Get(ctx, "only-cold"); !errors.Is(err, bigcache.ErrEntryNotFound) {
        smoke.Fail("hot must not see cold's key, got err: %v", err)
    }

    // 经缓存抽象：JSON 编解码，未命中为 cache.ErrMiss；逐调用 TTL 被忽略（§3）。
    if err := s.Cache.Set(ctx, "abstraction", "value", 1); err != nil {
        smoke.Fail("façade SET failed: %v", err)
    }
    time.Sleep(1100 * time.Millisecond)
    var av string
    if err := s.Cache.Get(ctx, "abstraction", &av); err != nil || av != "value" {
        smoke.Fail("per-call TTL must be ignored: err=%v, av=%v", err, av)
    }

    // 写爆硬顶的 evict 缓存（§4.2）。
    big := make([]byte, 900)
    for i := range 4000 {
        if err := s.Evict.Set(ctx, fmt.Sprintf("k-%d", i), big); err != nil {
            smoke.Fail("evict SET failed: %v", err)
        }
    }

    // HTTP 往返（Server bean 挂的 mux）。
    base := "http://" + ts.Addr
    smoke.Get(base + "/set").AssertBody("OK")
    smoke.Get(base + "/get").AssertBody("value")

    verifyObservability(ts.ActuatorAddr)
}
```

完整文件（含 Len/Iterator、life-window、统计与可观测等全部断言）见
[examples/basic/main.go](examples/basic/main.go)；自定义 `Driver` 在
[examples/basic/driver.go](examples/basic/driver.go)（§3.2），`apiServer` Server bean 在
[examples/basic/httpsvr.go](examples/basic/httpsvr.go)，可观测断言在
[examples/basic/observability.go](examples/basic/observability.go)。

### 1.4 运行与验证

```bash
cd examples/basic/ && ./check.sh      # 运行 examples/basic/；任一断言失败即非零退出
```

想手工拨弄，就用 `-manual` 起服务，用两个 handler 试：

```bash
go run . -manual
curl http://127.0.0.1:9090/set    # OK
curl http://127.0.0.1:9090/get    # value
```

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import _ "go-spring.org/starter-bigcache"
  └─ init()（observer.go）：
       gs.Provide(NewOTelObserver).Name("bigcache.observer")
         .As[Observer]().As[gs.PreStopper]().Condition(gs.OnMissingBean[Observer]())
  └─ init()（starter.go）：
       starter.Component("bigcache", Kind("bigcache"), Claims("${spring.bigcache}", ""), Config[Config]())
       gs.Provide(func(obs Observer) Driver { return DefaultDriver{Observe: obs} }).Name("DefaultDriver")
  └─ gs.Module(OnProperty("spring.bigcache"))：存在任一 spring.bigcache.* key 时触发
       └─ flatten.WithoutMapKeys(p, "spring.bigcache", []string{"default-driver"})
       └─ conf.BindEach(p, "${spring.bigcache}", func(name, c))
            ├─ r.Provide(newClient, ContextArg, ValueArg(name), ValueArg(c), TagArg(c.Driver))
            │     .Name(name).Destroy((*Cache).Close)
            └─ r.Provide(func(c *Cache, obs cache.Observer) *cache.Cache {
                   return cache.New(NewByteCache(c), cache.WithObserver(obs))
               }, TagArg(name)).Name("bigcache:" + name)   // 惰性

gs.Run()
  ├─ ctor newClient → d.CreateClient(ctx, name, c)
  │    DefaultDriver.CreateClient：
  │      bigcache.DefaultConfig(LifeWindow) + 其余六个旋钮 → bigcache.New(ctx, conf)
  │      → NewCache(client, name, d.Observe)              // 3 参：raw + 实例名 + Observer
  │           → NewRawCache(client)                       // 链尾适配器
  │           → NewObsCacheWith(tail, client, name, obs)  // 观测层
  │                → newStatObserverWith(client, name, obs)
  │                     obs == nil → 关闭本 cache 的指标观察
  │                     obs.ObserveStats(name, read) 注册统计回调（标签 instance=<name>）
  │      包装失败时先 client.Close() 再返回错误
  │    ctor 返回即 bean 完备：没有 Init 步骤；流量前唯一允许的改动是
  │    SetCacheWrapper 在链头外包一层自定义层。
  ├─ *cache.Cache bean "bigcache:<name>" 惰性；无人注入不实例化
  └─ 停机：observer 的 PreStop 先统一注销全部 gauge 回调；
       随后 Destroy 调 (*Cache).Close：ObsCache.Release → RawCache.Release → client.Close()
       （停止后台清理 goroutine；Close 幂等，重复调用返回首次结果）
```

两个值得知道的顺序事实：

- **gauge 注册在停机开始时结束，不在 `Close()` 里。** observer 用同一 instance 的新注册覆盖旧注册，
  并在 PreStop 统一结束全部注册；`Close()` 只负责逐层拆链并关闭 raw cache。
- **`Close()` 幂等。** `Cache` 用 `sync.Once` 只执行一次拆链与关闭，重复调用返回首次结果；
  底层 bigcache 的 close 本身不幂等，由这一层兜住。关闭路径只有一条——`Close()`——容器注册的销毁
  方法也是它。

### 2.2 命令面——走链条，因为 bigcache 没有 hook 点

bigcache（不像 gorm）不提供插件或拦截器接缝，所以逐调用可观测性只能靠持有 wrapper
本身（`client.go`）。这决定了公开类型的形状：

- `Get`/`Set`/`Delete` 被重新实现并观测——它们是承载业务流量的三个操作
  （`client.go`）。
- 其余原生方法（`Stats`、`Len`、`Capacity`、`Close`、`KeyMetadata`、`Iterator`）以纯委托
  形式重新导出，有意不观测。
- 原生 `*bigcache.BigCache` 保持私有；重组链条 = 在链头外包一层自定义层，不是绕过链条的暗道。

这些调用下面没有执行器：这里没有任何东西要走出进程，所以没有防护可施加。信号仍由这些调用自己发——
每次调用开 span、记 `bigcache.operation.total` 并写一行访问日志。因此本 starter 不接治理 bean、
也不要 `*outbound.Runtime`——那会是一个背后空无一物的接缝。

### 2.3 一次 `Get("key")` 未命中，逐层走读

```
c.Get(ctx, "key")                                                     [client.go:235]
      → 链头 ObsCache.Get → obs.observe(ctx, "get", fn)  [observe.go:103]
          span "get" 开始 {bigcache.instance, bigcache.operation}
          执行 fn → 下层 RawCache.Get → client.Get("key") → bigcache.ErrEntryNotFound
          statusOf(err) → "ok"                 [observe.go:91]
              未命中不算失败：缓存作出了回答，只是 key 不在
          span 属性 status="ok"，span 结束
          counter  bigcache.operation.total   {operation="get",status="ok",instance="hot"} += 1
          访问日志 tag _app_bigcache_access   {instance, operation, status, duration_ms}
  原样把 bigcache.ErrEntryNotFound 返回给调用方
```

span 上只有实例、操作和状态。key **绝不**进指标标签——缓存 key 来自开放集合，一旦成为标签，
序列数会无界增长（[observe.go:103-131](observe.go#L103-L131)）。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.bigcache.<name>.` 下（`config.go`）。

| key | 类型 | 默认值 | 行为与联动 | 配错后果 |
|-----|------|--------|-----------|----------|
| `driver` | string | — | Driver bean 名。留空则继承 `spring.bigcache.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 | 指定 bean 不存在 → 启动报错；两个 `Driver` bean 时留空 → 歧义报错。 |
| `spring.bigcache.default-driver` | string | — | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错。 |
| `shards` | int | 1024 | 分片数；bigcache 要求是 2 的幂。 | 非 2 的幂 → 启动时 `bigcache.New` 失败，并指名实例。 |
| `life-window` | duration | 10m | 条目存活多久后成为**陈旧**条目。整个实例一个值，不按条目。内部会截断成整秒，且判定是严格 `>`：超过 `life-window` 个整秒才算陈旧。**陈旧条目照样会被返回**——见下方 ⚠。 负值在绑定期报错。 | 短 → 频繁 churn；长 → 读到陈旧值。 |
| `clean-window` | duration | 1m | 后台清理器多久移除一次陈旧条目。**决定"何时读不到"的是它，不是 `life-window`**。0 关闭清理 goroutine。 负值在绑定期报错。 | 0 → 陈旧条目会一直被服务，直到容量淘汰把它挤掉。 |
| `max-entries-in-window` | int | 600000 | 仅启动期预分配提示——无运行时上限。 负值在绑定期报错。 | 估低 → 启动期 realloc 抖动。 |
| `max-entry-size` | int | 500 | 单条目预分配提示，单位字节。 负值在绑定期报错。 | 估低 → realloc 抖动。 |
| `hard-max-cache-size` | int | 0 | 内存硬顶，单位 MB；0 = 不限。 负值在绑定期报错。 | 无必要地设置 → 提前淘汰（丢最旧条目）。 |
| `stats-enabled` | bool | **true** | 记录每 key 命中/未命中/冲突计数，可经 `Stats()`/`KeyMetadata()` 读取，并导出为五个 `bigcache.hits`… gauge。**默认开，与 bigcache 自己的 `DefaultConfig` 不同**——本 starter 的头条 gauge 读的正是它（`config.go`）。 | 关 → 那些 gauge 被导出为常量 **zero** 而非缺省：面板上没命中就只说明计数器没开，不代表缓存是冷的。关掉同时也省掉 bigcache 在开启期间维护的每 key 记账，这是关它唯一的理由。 |

**Driver 选择**——`spring.bigcache.<name>.driver`
（`starter.go`）：starter 无条件注册内置 `DefaultDriver` bean——模块注册实现，
配置决定用哪个。留空 = 继承 `spring.bigcache.default-driver`（族级键，在公司基线里写一次即
"我们的缓存全走同一个 driver"）；它也留空则取容器中唯一的 `Driver` bean，仅当只有
`DefaultDriver` 时成立；设值 = 指定该 bean 名，指定的 bean 不存在则启动失败。应用自己提供
`Driver` 时给 bean 命名（`gs.Provide(...).Name("hook")`），写一次 `default-driver`，或只在
经它构建的实例上写 `driver`。

**⚠ `life-window` 不是读侧 TTL。** 它只是把条目标记为陈旧，并不会把它藏起来：`Get` 不看年龄，
一律返回；移除是清理器的职责——每个 `clean-window` 一次。因此在 `clean-window=0` 时，一个值可以
无限期活过它的 `life-window`，直到容量淘汰把它拿走。`examples/basic/` 对这个语义的两半都做了断言：同一个
1s 的 `life-window` 配两种清理器设置，一个条目没了、另一个照样返回。

**⚠ 整个实例一个 TTL。** BigCache 按单一全局 `life-window` 过期，没有按条目的 TTL。经缓存抽象
访问时，`SetBytes` 的 `ttlSeconds` 参数被**有意忽略**
（`bytecache.go`）——签名来自共享的 `cache.ByteCache` 契约，而 BigCache
没有任何东西可以兑现它。需要多个 TTL 档 → 定义多个命名实例。

### 3.1 beans

| bean | 类型 | 名字 | 注入方式 |
|------|------|------|---------|
| client | `*StarterBigCache.Cache` | `<name>` | `autowire:"<name>"` |
| 缓存抽象 | `*cache.Cache` | `bigcache:<name>` | `autowire:"bigcache:<name>"` |

`*cache.Cache` bean 是惰性的：无人注入则不实例化，因此没有配置开关
（`starter.go`）。在该边界上 `bigcache.ErrEntryNotFound` 映射为
`cache.ErrMiss`，且删除不存在的 key 不算错误（`bytecache.go`）。

### 3.2 扩展点

客户端装配由 `Driver` 接口负责（`driver.go`）：

```go
type Driver interface {
	CreateClient(ctx context.Context, name string, config Config) (*Cache, error)
}
```

把它作为**具名容器 bean** 提供——其构造函数可在装配期注入从配置文件绑定的配置——并在每个实例上
选中它：

```go
gs.Provide(func(c *MyConf) StarterBigCache.Driver { return myDriver{c} }).Name("hook")
```

```properties
spring.bigcache.<name>.driver=hook
```

这是触达 starter 未绑定的 `bigcache.Config` 字段（例如 `OnRemove`）的唯一途径。
[examples/basic/driver.go](examples/basic/driver.go) 注册了一个这样的 Driver bean，名为 `hook`，由
`spring.bigcache.default-driver=hook` 一次选中；它自己拥有整套装配并挂上 `OnRemove`，这也是
`examples/basic/` 能断言"钩子确实被触发"的原因。

Driver **自行归因构造失败**：它返回的错误会不经包装地到达容器，因此应当指名阶段与实例，例如
`errutil.Explain(err, "bigcache: create instance %q", name)`——范例见
[DefaultDriver](driver.go)。

---

## 4. 验证与故障演练

### 4.1 观测逐调用信号与统计 gauge

[examples/basic/](examples/basic/) 的 `observability.go` 导入 `starter-actuator` 与 `starter-otel`，
配置在 `examples/basic/conf/app.properties` 中开启：

```properties
spring.actuator.addr=127.0.0.1:9370
spring.observability.service-name=bigcache-example
spring.observability.trace.exporter=stdout
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics
```

```bash
cd starter/starter-bigcache/examples/basic && go run .    # 或 ./check.sh
# 制造流量，然后：
curl -s :9370/metrics | grep 'bigcache_'
# bigcache_operation_total{operation="get",status="ok",instance="hot"} 计数调用次数；
# bigcache_hits{instance="hot"} 仅在 stats-enabled=true 时增长
```

信号读法：计数器带 `operation=<get|set|delete>`、`status=<ok|error>`、
`instance=<name>`。未命中计入 `status="ok"`——命中率是 gauge 的职责，不在 status 轴上。gauge
在抓取时拉取（无逐调用开销），且是**按进程**而非按调用。meter scope 为
`go-spring.org/starter-bigcache`（`observer.go`）。

注意 `bigcache_operation_total` 只在**首个**同类操作之后出现：gauge 是可观测仪器
（始终上报），而计数器是事件（发生后才上报）。刚启动就 `grep` 不到并不代表接线坏了
——先打一次 `Get`。`examples/basic/observability.go` 断言 `bigcache_operation_total` 出现在
`/metrics` 上；其余序列可按上述方法自查。

### 4.2 淘汰演练（examples/basic/ 的 `evict` 实例）

`hard-max-cache-size=1`（1 MB）配 `max-entry-size=1024`，写超上限即淘汰最旧条目。可观测形状：
`bigcache_entries{instance="evict"}` 在上限处走平，同时被淘汰 key 的 `bigcache_misses` 上升。
`examples/basic/` 从缓存侧断言它：常驻条目数少于写入数，且 `OnRemove` 钩子被触发过。

### 4.3 缓存抽象接线，以及被忽略的 TTL

```go
_ = s.Cache.Set(ctx, "k", "v", 1)       // 经 *cache.Cache 抽象；1 = ttlSeconds
var v string
err := s.Cache.Get(ctx, "k", &v)        // JSON 解码进指针
if errors.Is(err, cache.ErrMiss) { /* 不存在 */ }
```

抽象用 JSON 序列化，未命中报 `cache.ErrMiss`；wrapper 报 `bigcache.ErrEntryNotFound`。注意 TTL
参数是**整数秒**（`ttlSeconds int`），不是 `time.Duration`。

要看到被忽略的 TTL：以 `ttlSeconds=1` 写入，睡过 1 秒再读——值仍在，因为过期只跟实例的
`life-window` 走（`bytecache.go`）。这一点由 `examples/basic/main.go` 的
Feature 5 断言，适配器层由 `bytecache_test.go` 覆盖。

### 4.4 启动失败演练：拒绝的 meter

仪器集每进程只构造一次，在第一个 cache 构造时。若自定义 `MeterProvider` 拒绝某个仪器，启动会
失败，并指名阶段，而不是从库里 panic 出来：

```
cannot wire bean hot(<注册处 file:line>): constructor returned error: bigcache: create gauge "bigcache.hits": <sdk error>
```

前一刻建好的原生 cache 会在退出路径上被关闭，因此构造失败不会留下淘汰 goroutine
（`driver.go`）。注意这是 `NewCache` 失败的**唯一**途径——被调用时原生
cache 已经打开且健康。

### 4.5 逐调用信号：span、计数器、访问日志

每次 `Get`/`Set`/`Delete` 都在 observe 一步发出三类信号（§2.3）：
以操作命名的 span（`get`/`set`/`delete`，属性 `bigcache.instance`、`bigcache.operation`、
`status`）、`bigcache.operation.total` 计数器，以及 tag `_app_bigcache_access` 下的一行访问日志
（失败 Warn、成功 Info；字段 `instance`、`operation`、`status`、`duration_ms`，失败时再加
`error`）。未命中记 `status="ok"`——缓存作出了回答。key 不会记录在任何一类信号上。span 骑着
span 属性载体，上层附加的属性照样会落到它上面。

---

## 5. 排障表

| 症状 | 最可能的原因 | 处置 |
|------|--------------|------|
| 启动失败：`bigcache: create instance "<name>": ...` | 原生缓存建不起来——最常见是 `shards` 不是 2 的幂 | 修正该实例的取值。 |
| 启动失败：`bigcache: create gauge "<metric>": ...` | 自定义 `MeterProvider` 拒绝了某个仪器（进程级） | 检查 OTel 配置；消息里点名的就是被拒的那个仪器。 |
| gauge 全零而 `Len()` 正常 | `stats-enabled` 被设成了 `false` | 对需要观察的实例改回 `true`。 |
| 一次停机/重启循环后 gauge 消失 | 停机开始时 observer 的 `PreStop` 一次性注销了所有 cache 的 gauge | 预期行为——注册活到停机开始为止，而不是 cache 关闭为止。 |
| `Close()` 调了两次 | `Close()` 已幂等：只执行一次拆链与关闭，重复调用返回首次结果 | 无需处理；容器销毁路径就是它。 |
| 值被截断 / realloc 抖动 | `max-entry-size` 估低 | 它是预分配提示——按真实条目大小设。 |
| 条目提前消失 | `hard-max-cache-size` 硬顶在淘汰最旧条目 | 调高或取消硬顶。 |
| 超过 `life-window` 的值仍被返回 | `life-window` 不会藏起条目，而没有东西把它移除——`clean-window=0` 时永远不会 | 设一个非零 `clean-window`，或把这个实例当作没有读侧 TTL。 |
| 传给 `Set` 的 TTL 过了还读到旧值 | `life-window` 是按实例的；逐调用 TTL 被忽略 | 按 `life-window` 设；或改用多个实例。 |
| 日志里没有逐调用记录 | 记录在 tag `_app_bigcache_access` 下（成功 Info、失败 Warn），日志级别高于 Info 时看不到成功行 | 按这个 tag 查，或调低级别。 |
| 两个副本数据不一致 | 条目在各进程堆内；副本之间没有任何失效同步 | 预期行为——需要一致性请用网络后端。 |

---

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 每实例 7 个可选 key + 1 个可选 driver key |
| 其中必填 | 0 |
| quickstart 前置外部依赖数 | 0 |
| 文档中"注意/坑"条数 | 4 |

一处有意偏离组件默认：`stats-enabled` 出厂为**开**，而 bigcache 自己的 `DefaultConfig` 是关。
理由见 §3——不开的话本 starter 的头条 gauge 就是静默的零，一个把自家指标抹掉的默认值，比一个
多花一张每 key 映射表的值更糟。在记账成本压过计数价值的地方逐实例关掉它即可。

设计嫌疑清单：

- 缓存抽象的 `ttlSeconds` 参数被接受后丢弃（`bytecache.go`）；共享接口无法
  表达 BigCache 的实例级 TTL。现在有三处在陈述它（适配器、README、本文 §3/§5）——风险不是读者
  看不到，而是这三处会各自漂移。

已移除：每实例 `health` 开关及其常量 UP 的 indicator——进程内堆缓存没有可探测的连通性，该
indicator 不可能失败，而一个常量 UP 项放进 AND 聚合的就绪判定里不携带任何信号。bigcache 是客户端
starter"health 默认开"规则的既有例外；它不贡献 `health.Indicator`，也没有 `ping` 探针。
