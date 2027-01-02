# starter-ants 使用说明 — 参考手册

详细使用参考。概览见 [README_CN.md](README_CN.md)。所有行为声明均已对照 starter 源码
（`starter.go`、`config.go`、`driver.go`）与共享契约 `cloud/gopool`与可运行的
[examples/basic/](examples/basic/)（`examples/basic/check.sh`，自断言、无外部依赖）。**ants 自身语义
（worker pool、purge、过载）见 [ants 文档](https://github.com/panjf2000/ants)** ——
下文只写 go-spring 的增量：装配、panic 策略、OTel 指标与优雅关闭。

**激活方式**：任意 `spring.ants.<name>` 条目。starter 通过
`gs.Module(gs.OnProperty("spring.ants"))` + `conf.BindEach` 注册，每个条目生成一个具名
`Pool` bean。`spring.ants` 前缀即实现名，因此每个条目都是实例，没有 `backend` 判别字段。
不配置就没有 bean；没有 `enabled` 开关。

---

## 1. 完整工程示例

一个含两个隔离 pool（小容量非阻塞 IO pool、较大阻塞 CPU pool）的服务，
panic 走共享上报链。文件树：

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

    "go-spring.org/cloud/gopool"
    "go-spring.org/log"
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-ants"
    "go-spring.org/stdlib/goutil"
)

// panics 统计经共享 goutil 链上报的任务 panic（§2.4）。
var panics atomic.Int64

func init() {
    // 任务 panic 由 goutil.Task recover 并经 goutil.ReportPanic 上报，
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
    IO  *gopool.Pool `autowire:"io"`
    CPU *gopool.Pool `autowire:"cpu"`
}

func init() {
    // gs 只装配根可达 bean：无注入且无 Export 的 Provide bean 在 prod
    // 不会实例化。.As[gs.Rooter]() 导出（或被别处注入）让容器物化它。
    gs.Provide(func() *Service {
        s := &Service{}
        // 演示负载：CPU pool 上跑 100 个计数任务
        go func() {
            time.Sleep(500 * time.Millisecond)
            var n atomic.Int64
            ctx := context.Background()
            var handles []*goutil.Status
            for range 100 {
                h, err := s.CPU.Submit(ctx, func(context.Context) { n.Add(1) }, goutil.DetachCancel)
                if err != nil {
                    log.Error(ctx, log.TagAppDef, err, "submit failed")
                }
                handles = append(handles, h)
            }
            for _, h := range handles {
                h.Wait() // 取代调用方自己的 WaitGroup
            }
        }()
        return s
    }).As[gs.Rooter]()
}
```

**conf/app.properties** —— 完整注释配置（取自 examples/basic/）：

```properties
# --- io pool：小容量，满载时快速失败而非排队 ------------------------------
spring.ants.io.size=2
spring.ants.io.nonblocking=true

# --- cpu pool：有界阻塞 pool，空闲 worker 回收 ----------------------------
spring.ants.cpu.size=8
spring.ants.cpu.expiry-duration=10s

# --- 可选 knob（默认值见 §3）----------------------------------------------
# spring.ants.cpu.driver=<bean 名>
# spring.ants.cpu.max-blocking-tasks=0
# spring.ants.cpu.pre-alloc=false
# spring.ants.cpu.disable-purge=false
```

**验证**（与 `examples/basic/check.sh` 同构）：

```bash
cd demo && go run .                       # 观察日志 "init ants pool success"
grep -c "recovered panic" <log>           # 提交 panic 任务之后
```

examples/basic/ 的程序化断言：100/100 任务执行、`IO.Stats().Cap==2`、`CPU.Stats().Cap==8`、满载非阻塞
pool 的第三次 Submit 返回 `gopool.ErrPoolOverload`、panic handler 触发。

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-ants
  └─ init():
       starter.Component("ants", ...)
       gs.Provide(gopool.NewOTelObserver).Name("ants.observer").
          As[gopool.Observer]().As[gs.PreStopper]().
          Condition(gs.OnMissingBean[gopool.Observer]())
       // 可选自定义指标观察者：gs.Provide(NewMyObserver)（覆盖默认 OTel）
gs.Run()
  ├─ gs.Module(gs.OnProperty("spring.ants")) 触发（前缀匹配：任意 spring.ants.* key）
  ├─ conf.BindEach("${spring.ants}") → 每个条目一份 Config（自动执行 expr + Config.Validate）
  │    （前缀即实现名，每个条目都是实例）
  ├─ 每个 name：r.Provide(ctor).Name(name).Destroy(release)
  │     ctor 装配 ①内置 DefaultDriver bean，无条件注册——条目的 `driver` key
  │         按名选它或公司 bean：`spring.ants.<name>.driver = <bean 名>`
  │         （默认 "" = 容器中唯一的 Driver bean；应用自己注册 Driver 后留空即
  │         歧义报错；指定的 bean 不存在则启动失败）
  │         ②Observer —— 默认 NewOTelObserver（或用户提供的替代实现）
  ├─ bean init：createPool → Driver bean（除非 `driver` 另指，即内置 DefaultDriver）
  │     .CreatePool → *gopool.Pool
  │     （ants.NewPool 挂 WithLogger(antsLogger)，包在 ants Terminal 外；NewPool 注册池状态
  │       gauge）；createPool 不包装 pool
  ├─ 就绪：Init/Run 钩子里即可使用 pool
  └─ 停机：observer 的 PreStop 在停机开始时统一注销各池的 OTel gauge 回调；
        Destroy 回调调用 Release() → 停止 purge goroutine、回收 worker；
        仍在队列里的任务被丢弃
```

设计说明：starter 用 `gs.Module`，是为了把 pool 的 bean name 传给 Driver。

Driver 契约：`Driver.CreatePool(ctx, name, Config, Observer) (*gopool.Pool, error)` 固定返回
族类型。提交路径（任务包装、指标、池状态注册）归族，架在 `gopool.Terminal` 之上；ants 的
Terminal（[`driver.go`](driver.go)）只负责入队和翻译 ants 原生错误。自定义 Driver 决定后端：
基于 `DefaultDriver`、按自己想要的配置建池，或用 `gopool.NewPool` 包一个自己的 Terminal。

### 2.2 一次 Submit 的逐层走读

`s.CPU.Submit(ctx, task, mode) (*goutil.Status, error)`：

1. `gopool.Pool.Submit`（`cloud/gopool`）先用 `goutil.Task` 构造任务 —— 它是 `goutil.Go`
   背后的构件，负责 解析 `mode`、安装 panic recover、交出完成句柄 —— 再把得到的裸闭包经
   `Terminal` 入队。ants 的 Terminal（`driver.go`）把原生的过载 / 关闭错误翻译成
   `gopool.ErrPoolOverload` / `gopool.ErrPoolClosed`，调用方无需 import ants。
   任务被拒绝时句柄为 nil，错误原样返回。
2. `gopool.Pool.Submit` 将提交结果上报给 `Observer.Submit(ctx, instance, status)`
   （`ok` / `overload` / `closed` / `error`，`ctx` 为提交调用的 context），热路径无锁。池状态 gauge 由
   `gopool.NewPool` 在构造时经 `Observer.ObserveStats` 注册（返回 error，注册被拒则构造失败）；
   `Observer` 为 nil 则无指标。各池的 gauge 回调由 observer 在停机开始时统一注销（`PreStop`）。
3. worker goroutine 上执行 `task(ctx)`；panic 由 `goutil.Task` recover 并经 `goutil.OnPanic`
   上报，先于句柄完成（见 §2.4）。

`Submit` 对齐 `goutil.Go`，`SubmitValue` 对齐 `goutil.GoValue`：context 作为入参而不是
闭包捕获，`Status.Wait` 取代调用方自己的 `WaitGroup`。

### 2.3 观察者 —— OTel 指标

| 扩展缝 | 签名 | 注册方式 | 用途 |
|--------|------|----------|------|
| `Observer` | `Submit(ctx context.Context, instance, status string)` / `ObserveStats(instance string, read func() Stats) error` | 内置 `NewOTelObserver`（bean `ants.observer`，`OnMissingBean[Observer]()`，导出为 `Observer` 与 `gs.PreStopper`） | 上报池指标；提供自定义 `Observer` bean 即可替换默认 OTel。 |

内置 OTel 指标（meter scope：`go-spring.org/starter-ants`）：

| 指标名 | 类型 | 单位 | 标签 | 说明 |
|--------|------|------|------|------|
| `ants.submit.total` | `Int64Counter` | `{task}` | `instance`、`status`（`ok`/`overload`/`closed`/`error`） | 按结果分类的任务提交计数。 |
| `ants.pool.cap` | `Int64ObservableGauge` | `{worker}` | `instance` | 池配置容量（无界池为 `-1`）。 |
| `ants.pool.running` | `Int64ObservableGauge` | `{worker}` | `instance` | 当前执行中的 worker 数。 |
| `ants.pool.free` | `Int64ObservableGauge` | `{worker}` | `instance` | 当前空闲可用 worker 数（无界池为 `-1`）。 |
| `ants.pool.waiting` | `Int64ObservableGauge` | `{worker}` | `instance` | 阻塞等待 worker 的任务数。 |

ants 是纯进程内组件（无外部依赖），因此不接入 resilience 执行器链，也不开逐提交 span
或访问日志。每个池通过 `meter.RegisterCallback` 独立注册 gauge 回调；池本身不注销注册，默认
`otelObserver` 在其 `PreStop`（停机开始、任何服务停止之前）一次性注销全部回调，不会上报正在拆除
的池或滞留内存引用。同一 instance 的再次注册会替换旧回调。

### 2.4 panic 与日志桥接

- panic recover 在 `goutil.Task` 里，与 `goutil.Go` 用的是同一个包装：任务 panic 在 worker 上被
  recover 并经 `goutil.OnPanic` 上报 —— 与 goroutine/handler/job panic 同一条链
  （`go-spring.org/log` 安装的结构化日志桥）—— 且先于 `Status.Wait` 返回。没有安装 ants 的
  panic handler，因为 panic 根本到不了 ants。
- `DefaultDriver.CreatePool` 安装 `ants.WithLogger(antsLogger{})`：将 ants 内部日志输出转发到
  `go-spring.org/log`，不再落回标准库 `log`。

需要自定义 panic 处理的进程，包装 `goutil.OnPanic` 即可。

### 2.5 停机

停机开始时 observer 的 `PreStop` 先一次性注销各池的 gauge 回调；随后 Destroy 回调调用
`pool.Release()`：停止后台 purge goroutine 并立即关闭池（`gopool.Pool.Release` 只调
`terminal.Release`，不注销 gauge）。仍在队列里的任务会被 ants 丢弃，业务侧在自己的 Stop 钩子里排空。
池层不提供停机等待：有界等待（`release-timeout`）在 destroy 阶段没有可处理的超时错误，因此不存在。

---

## 3. 逐 key 行为参考

前缀 `spring.ants.<name>.*` —— 多实例，每个条目都是实例，经 `conf.BindEach` 直接绑定
（没有 `backend` 判别字段）。

| key | 类型 | 默认值 | 校验规则 | 行为/联动 | 配错后果 |
|-----|------|--------|----------|-----------|----------|
| `driver` | string | `""` | — | 指定装配 pool 的 `Driver` bean 名。留空则取 `spring.ants.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 | 指定不存在的 bean → 启动报错。 |
| `spring.ants.default-driver` | string | `""` | — | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错。 |
| `size` | int | `256` | `pre-alloc=true` 时需 `> 0` | 最大并发 worker 数；`<= 0` = 无界（此时 `Stats().Cap` / `Stats().Free` 返回 `-1`）。 | 太小且 `nonblocking=false` → 提交方阻塞；太大 → 失去背压。 |
| `expiry-duration` | duration | `1s` | `>= 0` | 空闲 worker 回收周期（`0` 使用 ants 默认 1s）。 ⚠ `disable-purge=true` 时被忽略。 | 负数 → 绑定报错。过小 → worker 抖动；过大 → 空闲 goroutine 滞留。 |
| `pre-alloc` | bool | `false` | 需 `size > 0` | 预分配 worker-queue 内存。 | `pre-alloc=true` 且 `size <= 0` → 绑定报错（`Config.Validate`）。 |
| `max-blocking-tasks` | int | `0` | `>= 0`（`expr`） | 等待空闲 worker 的被阻塞提交方上限；`0` = 不限。 ⚠ `nonblocking=true` 时被忽略。 | 负数 → 绑定报错。`0` + 小池 + 阻塞模式 → 提交方无限堆积。 |
| `nonblocking` | bool | `false` | — | 池满时 `Submit` 立即返回 `gopool.ErrPoolOverload` 而非阻塞。 ⚠ 覆盖 `max-blocking-tasks`。 | 开启且不检查 Submit 错误 → 任务被静默丢弃。 |
| `disable-purge` | bool | `false` | — | worker 永不回收；无 purge goroutine。 ⚠ 使 `expiry-duration` 变死 key。 | 突发池会保持峰值 goroutine 数。 |

已与 `schema.json` 及 `config.go` 核对 —— 恰好这 7 个 key。

---

## 4. 验证与故障演练

### 4.1 单元测试与 examples/basic/ 冒烟

```bash
go test -race -v ./starter/starter-ants/...
go test -race -v ./starter/starter-ants/examples/basic/...
cd starter/starter-ants/examples/basic && ./check.sh
# 期望输出："Nonblocking pool correctly rejected submit"、
#           "Panic handler fired: 1 times"、"== OK =="、退出码 0
```

### 4.2 过载行为演练

`io.size=2` + `io.nonblocking=true`：提交两个阻塞在 channel 上的任务后提交第三个 ——
`Submit` 返回 `gopool.ErrPoolOverload`，同时 `ants.submit.total{instance="io",status="overload"}` 递增。

### 4.3 panic 演练

在任意 `DefaultDriver` pool 上提交 `func(){ panic("boom") }`：进程存活，panic 经
`goutil.ReportPanic` 上报（structured log）。

### 4.4 指标演练

引入 `starter-otel`（或配置全局 `otel.MeterProvider`）即可采集按 `instance` 分组的
`ants.submit.total` 与 `ants.pool.{cap,running,free,waiting}`；如需替换指标后端，
提供自定义 `gopool.Observer` bean 即可替换指标后端。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 没有 pool bean；autowire `Pool` 失败 | 未配置任何 `spring.ants.*` 条目 | 至少加一个 `spring.ants.<name>.*` 条目——任意条目即激活开关。 |
| 注入 `gopool.Pool` 或 `*ants.Pool` 失败 | `gopool.Pool` 是结构体不是接口；ants pool 不是 bean | 注入 `*gopool.Pool`（注册的 bean 类型）。 |
| 自定义 Driver bean 不生效 | 条目没有选中它（另有 `Driver` bean 时 `driver` 留空会在启动期报歧义） | 给 bean 命名，并每池按名指定：`spring.ants.<name>.driver = <bean 名>`。 |
| 启动报 `pre-alloc requires size > 0` | 同时配置了 `pre-alloc=true` 与 `size <= 0` | 将 `size` 设为正数，或关闭 `pre-alloc`。 |
| 任务被静默丢弃 | `nonblocking=true` 且未检查 `Submit` 错误 | 检查 `Submit` 错误（`errors.Is(err, gopool.ErrPoolOverload)`）。 |
| 提交方卡住 | 阻塞池满载且 `max-blocking-tasks=0` | 调大 `size`、设置 `max-blocking-tasks` 或开启 `nonblocking=true`。 |
| 池 panic 未被自定义逻辑观察 | 默认链只通过 `goutil.OnPanic` 上报 | 包装 `goutil.OnPanic`，或贡献自定义 `Driver` bean。 |
| 空闲时 goroutine 数偏高 | `disable-purge=true` 或 `expiry-duration` 过大 | 重新启用 purge / 调低 `expiry-duration`。 |
| panic 被上报两次 | `goutil.OnPanic` 包装器把 `prev(ctx, info)` 调了多次 | 最多链式转发 `prev(ctx, info)` 一次。 |

---

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 7 |
| 其中必填 | 0 |
| quickstart 前置外部依赖 | 0 |
| 单元测试 | `config_test.go`、`driver_default_test.go`、`driver_test.go`、`starter_test.go` |

设计要点：

1. 指标走标准 `Observer` 缝（默认 `NewOTelObserver`，`OnMissingBean[Observer]()`，bean
   `ants.observer` 导出为 `Observer` 与 `gs.PreStopper`）：热路径无锁计数器 + 每池一个
   OTel observable gauge 回调，由 observer 的 `PreStop` 在停机开始时统一注销。
2. 按池选 Driver 由 `Config.Driver`（`${driver:=}`）支持；包级选择键为 `spring.ants.default-driver`。
3. panic 直连共享 `goutil.OnPanic` 链，自定义处理包装 `goutil.OnPanic` 即可。
4. provider 注入带 `gs.TagArg("?")`：显式提供 nil 可关闭该池的指标观察。
