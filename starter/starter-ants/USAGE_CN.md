# starter-ants 使用说明 — 参考手册

详细使用参考。概览见 [README_CN.md](README_CN.md)。所有行为声明均已对照 starter 源码
（`starter.go`、`config.go`、`driver.go`、`pool.go`、`observer.go`）与可运行的
[example/](example/)（`example/check.sh`，自断言、无外部依赖）。**ants 自身语义
（worker pool、purge、过载）见 [ants 文档](https://github.com/panjf2000/ants)** ——
下文只写 go-spring 的增量：装配、任务观察者、panic 策略、OTel 指标与优雅关闭。

**激活方式**：任意 `spring.ants.<name>` 条目。starter 通过
`gs.Module(gs.OnProperty("spring.ants"))` + `conf.BindEach` 注册，每个条目生成一个具名
`Pool` bean。`spring.ants` 前缀即实现名，因此每个条目都是实例，没有 `backend` 判别字段。
不配置就没有 bean；没有 `enabled` 开关。

---

## 1. 完整工程示例

一个含两个隔离 pool（小容量非阻塞 IO pool、较大阻塞 CPU pool）的服务，panic 走共享上报链，
并接入自定义 `PoolObserver`。文件树：

```
demo/
├── go.mod
├── main.go
├── worker.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖）：

```
require (
    go-spring.org/spring       v1.3.x
    go-spring.org/starter-ants latest
    go-spring.org/starter-otel latest   // 可选：导出 ants OTel 指标
)
```

**main.go**：

```go
package main

import (
    _ "demo/worker"

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-ants"
    _ "go-spring.org/starter-otel"
)

func main() { gs.Run() }
```

**worker.go** —— 应用侧的完整 pool 面：

```go
package worker

import (
    "context"
    "sync/atomic"
    "time"

    "go-spring.org/log"
    "go-spring.org/spring/gs"
    StarterAnts "go-spring.org/starter-ants"
    "go-spring.org/stdlib/goutil"
)

// panics 统计经共享 goutil 链上报的任务 panic（§2.4）。
var panics atomic.Int64

func init() {
    // 观察共享链：池任务 panic 由 DefaultDriver 桥接进 goutil.ReportPanic，
    // 所有 recover 点（goroutine/handler/池任务）汇入同一条流。
    prev := goutil.OnPanic
    goutil.OnPanic = func(ctx context.Context, info goutil.PanicInfo) {
        panics.Add(1)
        log.Warn(ctx, log.TagAppDef, "recovered panic", log.Any("panic", info.Panic))
        prev(ctx, info)
    }
}

// Service 按名注入 pool（即 spring.ants 下的 map key）。
type Service struct {
    IO  StarterAnts.Pool `autowire:"io"`
    CPU StarterAnts.Pool `autowire:"cpu"`
}

func init() {
    // gs 只装配根可达 bean：无注入且无 Export 的 Provide bean 在 prod
    // 不会实例化。Export 成 gs.Rooter（或被别处注入）让容器物化它。
    gs.Provide(func() *Service {
        s := &Service{}
        // 演示负载：CPU pool 上跑 100 个计数任务
        go func() {
            time.Sleep(500 * time.Millisecond)
            var n atomic.Int64
            for range 100 {
                _ = s.CPU.Submit(func() { n.Add(1) })
            }
        }()
        return s
    }).Export(gs.As[gs.Rooter]())
}
```

**conf/app.properties** —— 完整注释配置（取自 example）：

```properties
# --- io pool：小容量，满载时快速失败而非排队 ------------------------------
spring.ants.io.size=2
spring.ants.io.nonblocking=true

# --- cpu pool：有界阻塞 pool，空闲 worker 回收 ----------------------------
spring.ants.cpu.size=8
spring.ants.cpu.expiry-duration=10s

# --- 可选 knob（默认值见 §3）----------------------------------------------
# spring.ants.cpu.driver=?
# spring.ants.cpu.max-blocking-tasks=0
# spring.ants.cpu.pre-alloc=false
# spring.ants.cpu.disable-purge=false
# spring.ants.cpu.release-timeout=0s
```

**验证**（与 `example/check.sh` 同构）：

```bash
cd demo && go run .                       # 观察日志 "init ants pool success"
grep -c "recovered panic" <log>           # 提交 panic 任务之后
```

example 的程序化断言：100/100 任务执行、`IO.Cap()==2`、`CPU.Cap()==8`、满载非阻塞
pool 的第三次 Submit 返回 `ants.ErrPoolOverload`、panic handler 触发、自定义
`PoolObserver` 观察到全部 101 个 CPU 任务。

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-ants
  └─ init():
       starter.Component("ants", ...)
       gs.Provide(NewOTelObserver).Condition(gs.OnMissingBean[Observer]())
       // 可选自定义任务观察者：gs.Provide(NewX).Export(gs.As[PoolObserver]())
       // 可选自定义指标观察者：gs.Provide(NewMyObserver)（覆盖默认 OTel）
gs.Run()
  ├─ gs.Module(gs.OnProperty("spring.ants")) 触发（前缀匹配：任意 spring.ants.* key）
  ├─ conf.BindEach("${spring.ants}") → 每个条目一份 Config（自动执行 expr + Config.Validate）
  │    （前缀即实现名，每个条目都是实例）
  ├─ 每个 name：r.Provide(ctor).Name(name).Destroy(destroyPool).Caller(1)
  │     ctor 装配 ①可选 Driver bean——无则回退内置 DefaultDriver；多个并存时
  │         可按名指定：`spring.ants.<name>.driver = <bean 名>`（默认 "?" = 按类型
  │         注入唯一 Driver bean；指定的 bean 不存在则启动失败）
  │         ②[]PoolObserver collection —— 容器收集所有 Export 成 PoolObserver 的
  │             bean（"?" 允许为空）
  │         ③Observer —— 默认 NewOTelObserver（或用户提供的替代实现）
  ├─ bean init：createPool → (Driver bean | DefaultDriver).CreatePool
  │     （ants.NewPool 挂 WithLogger(antsLogger) + WithPanicHandler(goutil.ReportPanic)）
  │     newObservedPool 在建池时折叠观察者链，并经 Observer.ObserveStats 注册池状态 gauge
  ├─ 就绪：Init/Run 钩子里即可使用 pool
  └─ 停机：destroyPool → 先注销 OTel gauge 回调，再按 release-timeout > 0 调用
        ReleaseTimeout，否则直接调用 Release()
```

设计说明：starter 用 `gs.Module` 而非 `gs.Group`，是为了把 pool 的 bean name 传给
`PoolObserver` 和 `Observer` 作为实例标签，并挂上 `Caller(1)` 便于报错定位。

### 2.2 一次 Submit 的逐层走读

`s.CPU.Submit(task)`：

1. `observedPool.Submit`（`pool.go`）按需调用建池时折叠好的 `PoolObserver` 链包裹任务，
   最内层是原任务；若无 `PoolObserver` bean，零闭包开销。
2. `antsPool.Submit`（`driver.go`）把任务交给 `*ants.Pool`。
3. `observedPool.Submit` 将提交结果上报给 `Observer.Submit(instance, status)`
   （`ok` / `overload` / `closed` / `error`），热路径无锁。
4. worker goroutine 上：若发生 panic，经 goutil 上报桥统一落日志（见 §2.4）。

### 2.3 观察者 —— 任务包裹与 OTel 指标

两套职责正交的扩展缝：

| 扩展缝 | 签名 | 注册方式 | 用途 |
|--------|------|----------|------|
| `PoolObserver` | `OnSubmit(name string, task func()) func()` | `gs.Provide(NewX).Export(gs.As[PoolObserver]())`（0..N） | 包裹每次提交的任务（透传上下文、耗时日志、按池限流）。 |
| `Observer` | `Submit(instance, status string)` / `ObserveStats(instance string, read func() Stats) (off func(), err error)` | 内置 `NewOTelObserver`（`OnMissingBean[Observer]()`，0..1） | 上报池指标；提供自定义 `Observer` bean 即可替换默认 OTel。 |

内置 OTel 指标（meter scope：`go-spring.org/starter-ants`）：

| 指标名 | 类型 | 单位 | 标签 | 说明 |
|--------|------|------|------|------|
| `ants.submit.total` | `Int64Counter` | `{task}` | `instance`、`status`（`ok`/`overload`/`closed`/`error`） | 按结果分类的任务提交计数。 |
| `ants.pool.cap` | `Int64ObservableGauge` | `{worker}` | `instance` | 池配置容量（无界池为 `-1`）。 |
| `ants.pool.running` | `Int64ObservableGauge` | `{worker}` | `instance` | 当前执行中的 worker 数。 |
| `ants.pool.free` | `Int64ObservableGauge` | `{worker}` | `instance` | 当前空闲可用 worker 数（无界池为 `-1`）。 |
| `ants.pool.waiting` | `Int64ObservableGauge` | `{worker}` | `instance` | 阻塞等待 worker 的任务数。 |

ants 是纯进程内组件（无外部依赖），因此不接入 resilience 执行器链，也不开逐提交 span
或访问日志。每个池通过 `meter.RegisterCallback` 独立注册 gauge 回调，并在 `Release()` /
`ReleaseTimeout()` 时注销，不会上报已销毁的池或滞留内存引用。

### 2.4 panic 与日志桥接

`DefaultDriver.CreatePool` 默认安装两条桥接：

- `ants.WithPanicHandler`：直连 `goutil.ReportPanic(context.Background(), p)` —— 与
  goroutine/handler/job panic 同一条 goutil 链（`go-spring.org/log` 安装的结构化日志桥）。
  ants 只交出 panic value，`ReportPanic` 在 worker 的 deferred recover 中执行，栈帧保留完整。
- `ants.WithLogger(antsLogger{})`：将 ants 内部日志输出转发到 `go-spring.org/log`，不再落
  回标准库 `log`。

需要自定义 panic 处理的进程，贡献自带 `ants.WithPanicHandler` 的 `Driver` bean 即可。

### 2.5 停机

`destroyPool` 会先注销该池的指标回调，然后：

- `release-timeout` 为 `0s`（默认）：调用 `pool.Release()`，立即关闭池并停止后台 purge
  goroutine；仍在队列里的任务会被 ants 丢弃，业务侧可在自己的 Stop 钩子里排空。
- `release-timeout` > 0：调用 `ReleaseTimeout(c.ReleaseTimeout)`，最多等待该时长让在途
  worker 跑完；超时后返回 `ants.ErrTimeout`。

---

## 3. 逐 key 行为参考

前缀 `spring.ants.<name>.*` —— 多实例，每个条目都是实例，经 `conf.BindEach` 直接绑定
（没有 `backend` 判别字段）。

| key | 类型 | 默认值 | 校验规则 | 行为/联动 | 配错后果 |
|-----|------|--------|----------|-----------|----------|
| `driver` | string | `?` | — | 指定装配 pool 的 `Driver` bean 名；`?` 按类型注入唯一 Driver bean（无则回退 `DefaultDriver`）。 | 指定不存在的 bean → 启动报错。 |
| `size` | int | `256` | `pre-alloc=true` 时需 `> 0` | 最大并发 worker 数；`<= 0` = 无界（此时 `Cap()` / `Free()` 返回 `-1`）。 | 太小且 `nonblocking=false` → 提交方阻塞；太大 → 失去背压。 |
| `expiry-duration` | duration | `1s` | `>= 0` | 空闲 worker 回收周期（`0` 使用 ants 默认 1s）。 ⚠ `disable-purge=true` 时被忽略。 | 负数 → 绑定报错。过小 → worker 抖动；过大 → 空闲 goroutine 滞留。 |
| `pre-alloc` | bool | `false` | 需 `size > 0` | 预分配 worker-queue 内存。 | `pre-alloc=true` 且 `size <= 0` → 绑定报错（`Config.Validate`）。 |
| `max-blocking-tasks` | int | `0` | `>= 0`（`expr`） | 等待空闲 worker 的被阻塞提交方上限；`0` = 不限。 ⚠ `nonblocking=true` 时被忽略。 | 负数 → 绑定报错。`0` + 小池 + 阻塞模式 → 提交方无限堆积。 |
| `nonblocking` | bool | `false` | — | 池满时 `Submit` 立即返回 `ants.ErrPoolOverload` 而非阻塞。 ⚠ 覆盖 `max-blocking-tasks`。 | 开启且不检查 Submit 错误 → 任务被静默丢弃。 |
| `disable-purge` | bool | `false` | — | worker 永不回收；无 purge goroutine。 ⚠ 使 `expiry-duration` 变死 key。 | 突发池会保持峰值 goroutine 数。 |
| `release-timeout` | duration | `0s` | `>= 0` | 停机时通过 `ReleaseTimeout` 等待在途 worker 的上限；`0s` 直接 `Release`。 | 负数 → 绑定报错。过小 → 慢任务未跑完导致停机返回 `ants.ErrTimeout`。 |

已与 `schema.json` 及 `config.go` 核对 —— 恰好这 8 个 key。

---

## 4. 验证与故障演练

### 4.1 单元测试与 example 冒烟

```bash
go test -race -v ./starter/starter-ants/...
go test -race -v ./starter/starter-ants/example/...
cd starter/starter-ants/example && ./check.sh
# 期望输出："Nonblocking pool correctly rejected submit"、
#           "Panic handler fired: 1 times"、
#           "PoolObserver observed CPU tasks: 101"、"== OK =="、退出码 0
```

### 4.2 过载行为演练

`io.size=2` + `io.nonblocking=true`：提交两个阻塞在 channel 上的任务后提交第三个 ——
`Submit` 返回 `ants.ErrPoolOverload`，同时 `ants.submit.total{instance="io",status="overload"}` 递增。

### 4.3 panic 演练

在任意 `DefaultDriver` pool 上提交 `func(){ panic("boom") }`：进程存活，panic 经
`goutil.ReportPanic` 上报（structured log）。

### 4.4 指标演练

引入 `starter-otel`（或配置全局 `otel.MeterProvider`）即可采集按 `instance` 分组的
`ants.submit.total` 与 `ants.pool.{cap,running,free,waiting}`；如需替换指标后端，
提供自定义 `StarterAnts.Observer` bean 即可。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 没有 pool bean；autowire `Pool` 失败 | 未配置任何 `spring.ants.*` 条目 | 至少加一个 `spring.ants.<name>.*` 条目——任意条目即激活开关。 |
| 注入 `*ants.Pool` 失败 | 写了具体类型 `*ants.Pool` 而非接口 `StarterAnts.Pool` | 改为注入 `StarterAnts.Pool` 接口。 |
| 自定义 Driver bean 不生效 | 容器内有多个 `Driver` bean 或未按名指定 | 每池按名指定：`spring.ants.<name>.driver = <bean 名>`（默认 `"?"` 按类型注入唯一 Driver bean）。 |
| 启动报 `pre-alloc requires size > 0` | 同时配置了 `pre-alloc=true` 与 `size <= 0` | 将 `size` 设为正数，或关闭 `pre-alloc`。 |
| 任务被静默丢弃 | `nonblocking=true` 且未检查 `Submit` 错误 | 检查 `Submit` 错误（`errors.Is(err, ants.ErrPoolOverload)`）。 |
| 提交方卡住 | 阻塞池满载且 `max-blocking-tasks=0` | 调大 `size`、设置 `max-blocking-tasks` 或开启 `nonblocking=true`。 |
| 池 panic 未被自定义逻辑观察 | 默认链只通过 `goutil.OnPanic` 上报 | 包装 `goutil.OnPanic`，或贡献自定义 `Driver` bean。 |
| 自定义 `PoolObserver` 不生效 | bean 未 Export 成 `PoolObserver` | `gs.Provide(NewX).Export(gs.As[StarterAnts.PoolObserver]())`。 |
| 空闲时 goroutine 数偏高 | `disable-purge=true` 或 `expiry-duration` 过大 | 重新启用 purge / 调低 `expiry-duration`。 |
| panic 被上报两次 | `goutil.OnPanic` 包装器把 `prev(ctx, info)` 调了多次 | 最多链式转发 `prev(ctx, info)` 一次。 |

---

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 8 |
| 其中必填 | 0 |
| quickstart 前置外部依赖 | 0 |
| 单元测试 | `config_test.go`、`driver_test.go`、`observer_test.go`、`starter_test.go` |

已解决的历史设计嫌疑：

1. ~~（已修）~~ `MetricsObserver.Snapshot()` 返回半空统计需手工 `Enrich`，且每次 `Submit`
   热路径都拿 `RLock` —— 已替换为对齐 `starter-bigcache` 的标准 `Observer` 缝（默认
   `NewOTelObserver`，`OnMissingBean[Observer]()`）：热路径无锁计数器 + 池销毁时注销的
   OTel observable gauges。
2. ~~（已修）~~ 按池选 Driver —— 已由 `Config.Driver`（`${driver:=?}`）支持。
3. ~~（已修）~~ 包级全局 `SetPanicHandler` —— 已移除，panic 直连 `goutil.ReportPanic`，
   自定义走 `Driver` bean。
4. ~~（已修）~~ 包级全局 `RegisterObserver` —— 已改为容器收集 `[]PoolObserver` 在建池时折叠
   （为空时零包装开销）。
