# batch

[English](README.md) | [中文](README_CN.md)

`batch` 是批处理 / 短任务抽象——Go 惯用法版的 Spring Batch + Spring
Cloud Task——并附带 Go-Spring runner。[`Job`](job.go) 是有序的 `Step` 列表;
[`ChunkStep`](chunk.go) 按分块读→处理→写→提交;[`JobRepository`](repository.go)
持久化进度,崩溃后从最近一次提交的 chunk 恢复。

在 Go-Spring 应用里,导入本包会注册默认 [`Observer`](observe.go);当应用至少注册了
一个 [`JobDefinition`](definition.go) bean 时,还会注册 runner:应用就绪时触发
`run-on-startup` 任务,关闭时排空,并导出 [`*Launcher`](launcher.go) bean 供按需触发。
runner 不监听网络端口;持久化后端由独立 starter 贡献 `JobRepository` bean(见
`starter-batch-redis`)。

## 特性

- 泛型 `Reader[T]` / `Processor[I,O]` / `Writer[T]`——纯接口,无 XML、无注解。
- `ChunkStep[I, O]`——按 chunk 读、处理、写、提交;已提交的 chunk 重启后不重读。
- `Func(name, fn)`——把一次性函数包成单步 Cloud Task job。
- `JobRepository` 缝隙 + 内建 `NewMemoryRepository()`(测试用);持久化后端由
  starter 贡献 bean(见 `starter-batch-redis`)。
- Reader 可实现 `Checkpointer` 持久化位置;Reader/Writer 可实现 `Closer` 释放资源。
- 韧性:设置 `ChunkStep.Retry` 或注入 `chain.Executor`,为每个 chunk 加重试。
- Go-Spring runner:`Provide` / `JobDefinition`、`*Launcher`、`spring.batch.*`
  配置、`run-on-startup`(Cloud Task)或定时触发、优雅排空。

## 用法(仅引擎)

```go
package main

import (
    "context"
    "fmt"

    "go-spring.org/cloud/experimental/batch"
    "go-spring.org/log"
)

func main() {
    items := []int{1, 2, 3, 4, 5}
    i := 0

    step := &batch.ChunkStep[int, int]{
        Name:      "double",
        ChunkSize: 2,
        Reader: batch.ReaderFunc[int](func(ctx context.Context) (int, bool, error) {
            if i >= len(items) {
                return 0, false, nil
            }
            v := items[i]
            i++
            return v, true, nil
        }),
        Processor: batch.ProcessorFunc[int, int](func(_ context.Context, v int) (int, bool, error) {
            return v * 2, true, nil
        }),
        Writer: batch.WriterFunc[int](func(_ context.Context, out []int) error {
            fmt.Println("wrote:", out)
            return nil
        }),
    }

    job := &batch.Job{Name: "doubler", Steps: []batch.Step{step}}
    _, _ = job.Run(log.RootFields(), batch.NewMemoryRepository(), batch.Params{"date": "2026-07-19"})
}
```

## Runner(Go-Spring 集成)

导入 `go-spring.org/cloud/experimental/batch`,为每个批任务注册一个 `JobDefinition`,
然后要么打开 `run-on-startup=true`(Cloud Task),要么在另一个 bean(比如
`cloud/scheduling` job)里通过导出的 `*Launcher` bean 触发它。

### 注册任务

`batch.Provide` 会以任务名命名 bean 并将其导出为 `JobDefinition`,这样 runner
就能收集它并按名字匹配到对应配置项。

```go
import (
    "go-spring.org/cloud/experimental/batch"
)

var reportStep = batch.Func("generate", func(ctx context.Context) error {
    return svc.GenerateReport(ctx)
})

func main() {
    // Cloud Task:一次性函数包装为单步 job。
    batch.Provide("report", reportStep)

    // 分块任务:一个或多个有类型的 step 组合成 job。
    batch.Provide("reconcile", &batch.ChunkStep[Row, Row]{
        Name:      "load",
        Reader:    &csvReader{path: "/data/txn.csv"},
        Writer:    &sqlWriter{db: db},
        ChunkSize: 500,
    })

    gs.Run()
}
```

### 声明哪些任务在启动时运行

```properties
# 应用就绪后触发一次 "report"(Cloud Task)。
spring.batch.jobs.report.run-on-startup=true
spring.batch.jobs.report.params.date=2026-07-19

# "reconcile" 没有配置项:由其他 bean(scheduling.Job、HTTP handler 等)
# 通过注入 *Launcher 按需触发。
```

配置了却没有同名 `JobDefinition` bean 是**快速失败的启动错误**——拼写错误会在启动时
暴露,而不是变成一个悄无声息永不触发的任务。

### 两种形态:Cloud Task 与定时批处理

| 形态       | 触发方式                                                     | 配置                                                     |
|------------|--------------------------------------------------------------|----------------------------------------------------------|
| Cloud Task | 应用就绪时触发一次。                                          | `spring.batch.jobs.<name>.run-on-startup=true`           |
| 定时批处理 | 每次 `cloud/scheduling` 触发(cron / fixed-rate / fixed-delay)时触发。 | 一个注入 `*Launcher` 的 `*scheduling.Job` bean |

```go
import (
    "go-spring.org/cloud/experimental/batch"
    "go-spring.org/cloud/scheduling"
)

type NightlyReconcile struct {
    Launcher *batch.Launcher `autowire:""`
}

func NewNightlyReconcile(l *batch.Launcher) (*scheduling.Job, error) {
    tr, err := scheduling.ParseCron("0 2 * * *")
    if err != nil {
        return nil, err
    }
    n := &NightlyReconcile{Launcher: l}
    return scheduling.NewJob("nightly-reconcile", tr, n.Run), nil
}

func (n *NightlyReconcile) Run(ctx context.Context) error {
    _, err := n.Launcher.Launch(ctx, "reconcile", batch.Params{
        "date": time.Now().Format("2006-01-02"),
    })
    return err
}
```

启动触发与手工触发共用同一个 repository,所以无论如何触发,重启语义一致。

### 进度存储(JobRepository)

runner 分三步选择 repository:

1. 若设置了 `spring.batch.repository`,必须存在同名 repo bean。找不到即**启动快速失败**。
2. 否则,如果只存在一个 repo bean,就用它(常见场景:应用导入了一个持久化后端
   starter,例如 `starter-batch-redis`)。
3. 否则,runner 回退到 `NewMemoryRepository()`。这是**进程内**的实现,进程崩溃会
   丢失全部进度,仅适合测试与 demo。

多个 repo bean 但未显式设置 `spring.batch.repository` 是**启动快速失败**——
静默选一个只会让操作者迷惑。

### 优雅停机

收到 `SIGTERM` 后,runner 取消所有在途启动型运行并等它们结束,受
`spring.batch.drain-timeout`(默认 `30s`)约束。遵守 context 的 step 会及时返回,
并把 step 留在 `stopped` 状态——下次启动可以从最后一次提交的 checkpoint **续跑**。

### 配置项参考

| 键                                             | 默认    | 说明                                                                                          |
|------------------------------------------------|---------|-----------------------------------------------------------------------------------------------|
| `spring.batch.enabled`                         | `true`  | 启用 runner(注册 ≥1 个 `JobDefinition` 后才真正生效)。                                       |
| `spring.batch.repository`                      | —       | 用作进度存储的 `JobRepository` bean 的名字。                                                   |
| `spring.batch.drain-timeout`                   | `30s`   | `Stop` 等待在途启动型运行的最长时间。                                                          |
| `spring.batch.jobs.<name>.run-on-startup`      | `false` | 为 `true` 时,应用就绪后触发一次该任务。                                                       |
| `spring.batch.jobs.<name>.params.<k>`          | —       | 启动触发时的参数。与任务名一起构成 repository 中的 job 实例标识。                              |

### 日志 tag

runner 的运行期日志使用 tag `_app_batch`。如需与主日志分开单独调整,可为该 tag
绑定独立的 logger:

```properties
logger.batch.type=Logger
logger.batch.level=WARN
logger.batch.tag=_app_batch
```

## 重启语义

- 提交发生在 chunk 写入成功**之后**。写完还没提交就崩溃,重启会重放这个
  chunk——writer 必须幂等才能做到 exactly-once。
- 已完成的 step 重启时跳过;被中断的 step 从持久化的 `Checkpoint` 处恢复
  (若 reader 实现了 `Checkpointer`)。
- 同名 + 同 params 的两次运行是同一个 instance;第二次调用会恢复第一次的执行。

## 示例

见 [`examples/basic/`](examples/basic/) 中可运行的演示(Redis 持久化仓库 +
崩溃/续跑冒烟)。完整参考见 [USAGE_CN.md](USAGE_CN.md)。
