# source 使用说明

[English](USAGE.md) | [中文](USAGE_CN.md)

`cloud/governance/capability/source` 负责把治理文档从它存放的地方送到应用这份文档的控制面根。这个包只管文档怎么到达，不管文档是什么意思。`timeoutretry`、`fault` 这样的根声明文档的类型，这个包负责读取、解析、监听和投递这个类型的文档。

## 1. 包里有什么

| 名称 | 种类 | 作用 |
| --- | --- | --- |
| `Source[T]` | 接口 | 保存类型为 `T` 的最新已提交文档，并把每一份新文档投递给唯一的订阅方。 |
| `Snapshot[T]` | 结构体 | 文档的一个版本：内容、版本号和来源。 |
| `PushSource[T]` | 结构体 | 现成的 `Source[T]`，只有一份快照和一个订阅方。 |
| `FileSource[T]` | 结构体 | 监听一个文件的 `Source[T]`，文件变化时重新加载。 |
| `FileConfig` | 结构体 | 文件源可以绑定的配置，只有 `Path` 一个字段。 |
| `Parse[T]` | 函数 | 用配置文件格式解析字节，再绑定成 `T`。 |
| `ContentVersion` | 函数 | 由文档的字节算出一个短的版本号。 |
| `Root[T]`、`Arm` | 结构体、函数 | 消费方：根应用每一份快照，并记录结果。 |
| `Report`、`State`、`Reporter` | 结构体、类型、接口 | 一个根的收敛状态，actuator 对外展示的就是它。 |

这个包不 import 任何文档类型。`T` 总是由调用方给出，文档类型定义在控制面和数据面的包里。

## 2. 解析文档

```go
func Parse[T any](name string, data []byte, format string) (T, error)
```

`Parse` 先用应用配置同一套 reader 解析字节，把结果拍平，再用 `conf.Bind` 绑定成 `T`。

`name` 是文档的标识，比如一个路径或配置中心的一个 key。它有两个用途。一是给错误信息加上标识。二是当 `format` 为空时，按文件扩展名挑 reader。名字里没有扩展名时按 properties 解析。显式传入的 `format` 优先于扩展名，写成 `yaml` 这样的格式名或 `.yaml` 这样的扩展名都可以。

| 扩展名 | reader |
| --- | --- |
| `.json` | JSON |
| `.properties`、`.props` | Java properties |
| `.yaml`、`.yml` | YAML |
| `.toml`、`.tml` | TOML |

键空间由 `T` 自己声明。`T` 的每个顶层字段在自己的 `value` 标签上写完整的键，下级字段的键相对于它的上层。仓库里的两种文档正好覆盖了两头。`resilience.TimeoutRetrySettings` 只有一个字段，标签是 `${services:=}`，所以它的文件从 `services[0].service=...` 开始。`fault.Document` 的字段标签是 `${spring.fault.run-id}`、`${spring.fault.client:=}` 和 `${spring.fault.server:=}`，所以它的文件从 `spring.fault.` 开始。

绑定遵守 `conf.Bind` 的规则：

- `T` 没有声明的键会被忽略。
- 文档里一个 `T` 声明的键都没有时，绑出来的是 `T` 的零值，这不算错误。
- 标签里没有默认值的字段，缺了键就绑定失败。
- 每个字段的 `expr` 标签都会求值，求值失败则绑定失败。
- `T` 有 `Validate() error` 方法时，`conf.Bind` 在所有字段绑完以后调用它。

这里不检查文档是不是属于这个根。被清空的配置段和有意的空文档读出来是一样的，所以不允许为空的文档要在自己的绑定里说出来。`fault.Document` 的做法是把 `spring.fault.run-id` 设为必填。

`Parse` 自己会返回三种错误。格式没有注册 reader 时返回 `unsupported config format "<format>"`。reader 解析不了字节时返回 `source <name>: parse failed`。绑定失败时返回 `source <name>: bind failed`，后面跟着绑定给出的原因。

`gs/gs-console` 发布文档前也用这个函数校验，所以控制台接受的文档，source 也接受。

## 3. `Source` 契约

```go
type Source[T any] interface {
    Snapshot() Snapshot[T]
    Subscribe(cb func(ctx context.Context, snapshot Snapshot[T]))
}
```

`Snapshot` 返回最新已提交的文档，它是一次纯内存读取。`Snapshot` 不会去拉取数据，因为根在启动过程中调用它，阻塞的读取会把启动卡住。

```go
type Snapshot[T any] struct {
    Value   T      // 已提交的文档
    Version string // source 给这份文档的版本号
    Source  string // 文档的来源，比如 "etcd:/app/governance.yaml"
}
```

`Version` 对根是不透明的。根把它显示在报告里，并用它跳过已经应用过的版本。文档变了，source 给的版本号也要变。`Source` 由实现填写，仓库里出现的值有 `default`、`file:<path>`、`etcd:<key>`、`consul:<key>`、`nacos:<group>/<dataId>` 和 `k8s:<namespace>/<name>#<key>`。

`Subscribe` 注册 source 唯一的消费者。再调用一次会替换掉前一个回调。

source 遵守下面几条：

- 第一次读取是构造的一部分。构造函数返回时，`Snapshot` 里已经是最新已提交的文档。读不到文档的 source 让构造函数失败，进程启动失败。
- 零值的 `Value` 表示 source 确实读到的一份空文档，它从不表示「还没加载」。
- 投递是串行的。回调不会和自己并发执行。
- 投递只向前走。source 不会投递比已投递内容更旧的内容。
- 回调不会看到解析或绑定失败的文档。遇到坏文档，source 保留上一份好的快照并打日志。
- 回调没有错误返回值。回调里的失败只进日志，不会传回 source。

交给回调的 ctx 属于这一次变更。source 会把变更的坐标放到 ctx 上，`FileSource` 还会加一个 `trace_id`，这样根打日志时用的是同一个标识。source 对这次投递没有什么可说的，就传 `log.RootFields`。

接口里没有 `Close`。持有资源的 source 自己导出 `Close() error`，注册这个 source 的 bean 把这个方法交给 `Destroy`。

## 4. `PushSource`

```go
func NewPushSource[T any](initial T, source ...string) *PushSource[T]
func (s *PushSource[T]) Push(ctx context.Context, snapshot Snapshot[T])
```

`NewPushSource` 返回一个已经持有 `initial` 的 source。初始值是一份已提交的文档，传零值的意思是「从空文档开始」。可选的名字用来填 `Snapshot.Source`。

`Push` 把一份快照设为最新的快照。已经注册了回调时，`Push` 还会把这份快照连同传入的 ctx 一起投递给回调。还没有 `Subscribe` 时，`Push` 只更新快照，根会在装配时自己读到它。投递的快照里 `Source` 为空时，沿用 source 自己的名字。

`PushSource` 没有加锁。`Subscribe` 必须在第一次并发的 `Push` 之前完成，容器给的正是这个顺序，因为根在装配期间订阅，source 的投递循环在装配之后才启动。

适配器嵌入 `PushSource` 来成为一个 `Source`，嵌入的同时也把 `Push` 提升了出去。`Push` 会绕过适配器自己的解析和去重，所以适配器的调用方不能在适配器上调 `Push`。

## 5. `FileSource`

```go
func NewFileSource[T any](ctx context.Context, path string) (*FileSource[T], error)
func (s *FileSource[T]) Run(ctx context.Context) error
func (s *FileSource[T]) Close() error
```

`NewFileSource` 把文件读取并解析一次，返回持有这份结果的 source。快照的 `Source` 是 `file:<path>`，`Version` 是文件字节算出的 `ContentVersion`。文件读不了时返回 `file source: read <path> failed`，文件解析不了时返回第 2 节说的错误。两种情况都让构造函数失败。

`Run` 是 `gs.Runner` 钩子，容器在所有 bean 装配完以后调用它。它启动一个监听器，然后立刻返回。监听器监听的是文件所在的目录，不是文件本身，所以用改名方式替换文件的更新也能被发现。这个目录里的每个事件都会触发一次重新加载。监听器创建不了，或者目录加不进去时，`Run` 返回错误。还没有根订阅时，`Run` 打一条带路径的 Warn，监听器照样启动。

重新加载会再读一次、再解析一次文件：

- 读取或解析失败：source 打一条 Error，保留上一份好的快照，不投递。
- 文件内容没变：不投递。只 touch 没有编辑，版本号不会变。
- 内容变了：source 投递新文档。这次投递带一个新的 `trace_id` 和 `path` 字段。

监听器自己报出的错误不记日志。监听器的通道关闭时，循环结束。

`Close` 停掉监听器，并等重新加载的循环返回，所以关掉的 source 不会再投递。没启动过的 source 也可以调 `Close`，调多次也可以。它返回监听器自己的关闭错误。

`FileConfig` 是文件源配置可以绑定的形式：

```go
type FileConfig struct {
    Path string `value:"${path}"`
}
```

这个键是 `path`，挂在调用方传进来的前缀之下。仓库里目前没有任何地方绑定 `FileConfig`。示例里的文件源把路径当作普通参数直接传给 `NewFileSource`。

## 6. `Root` 和 `Arm`

```go
func Arm[T any](ctx context.Context, name string, src Source[T],
    apply func(ctx context.Context, doc T) error) (*Root[T], error)

func (r *Root[T]) Refresh(ctx context.Context, doc T) error
func (r *Root[T]) Status() Report
```

`Arm` 是根消费 source 的方式，它依次做三件事。先应用 source 当前的快照。再订阅 source。最后返回根。

第一次应用发生在装配期间。这次应用失败时，`Arm` 返回错误，进程启动失败。之后的推送没有人能当场处理，所以应用失败时只打日志并记进报告，上一份文档继续生效。

每一份推送来的快照都走同一个 `apply`。版本号和已应用的版本号相同的快照会被跳过。成功时根打 `<name>: config applied`。失败时根打 `<name>: config apply failed`，并带上错误。

`Refresh` 不经过 source，直接把一份文档推进数据面，并返回应用的错误。`Refresh` 不改报告。

根不能并发使用。它的 source 一次只投递一个变更，初次加载发生在装配期间。

## 7. 谁来提供 source

根不注册自己的传输。每个控制面根的包在 `init` 里注册两个 bean：

- 一个默认的 source，是用零值文档建的 `NewPushSource`，名字是 `default`。这个 bean 带条件，已经有别的 `Source[T]` 时它不生效，所以没有配置传输的进程从空文档启动。
- 中心，它是一个 `Root[T]`。它的构造函数接收数据面的管理器和 source，调用 `Arm`，并导出成 `gs.Rooter` 和 `source.Reporter`。

| 根 | 文档类型 | 默认 source bean | 中心 bean |
| --- | --- | --- | --- |
| `loadbalance` | `loadbalance.Settings` | `selection.source` | `selectionCenter` |
| `timeoutretry` | `resilience.TimeoutRetrySettings` | `limits.source` | `limitsCenter` |
| `ratelimit` | `resilience.RateLimitSettings` | `rateLimit.source` | `rateLimitCenter` |
| `circuitbreaker` | `resilience.BreakerSettings` | `breaker.source` | `breakerCenter` |
| `admission` | `admission.Settings` | `admission.source` | `admissionCenter` |
| `fault` | `fault.Document` | `fault.source` | `faultCenter` |

一个根只能有一个 `Source[T]`。同类型的 bean 有两个时注入是有歧义的，容器会拒绝。

根的包被 import 了，这个根才存在于进程里。治理各 starter 把六个根都 import 进来，这样它们注册的 source 才有消费者。

有三类代码会注册真正的 source：

- `starter-governance-consul`、`starter-governance-etcd`、`starter-governance-k8s` 和 `starter-governance-nacos` 给每个配置了的根注册一个远程 source。`spring.governance.source.backend` 选 starter，各自的键列在各个 starter 的 README 里。这些 source 嵌入 `PushSource`，以 `gs.Runner` 的身份启动，并共用进程里唯一的一个客户端。
- 治理相关的示例注册 `FileSource` bean，写法见下面这段代码。
- 别的推送方，比如一条控制台事件流，可以自己建一个 `PushSource` 然后调 `Push`。

```go
gs.Provide(func(ctx context.Context) (*source.FileSource[resilience.TimeoutRetrySettings], error) {
    return source.NewFileSource[resilience.TimeoutRetrySettings](ctx, "conf/timeoutretry.properties")
}, gs.IndexArg(0, gs.ContextArg())).
    Name("example.timeoutretry.source").
    Destroy((*source.FileSource[resilience.TimeoutRetrySettings]).Close).
    As[source.Source[resilience.TimeoutRetrySettings]]().As[gs.Runner]()
```

中心能注入到这个 source，靠的是 `As[source.Source[T]]` 这个导出。文件的监听能启动，靠的是 `As[gs.Runner]` 这个导出。停机时监听能停下，靠的是 `Destroy`。

## 8. 报告

```go
type State string

const (
    StateReady State = "ready"
    StateFailed State = "failed"
)

type Report struct {
    Root     string    `json:"root"`
    Source   string    `json:"source"`
    Applied  string    `json:"applied"`
    Seen     string    `json:"seen"`
    State    State     `json:"state"`
    Error    string    `json:"error,omitempty"`
    At       time.Time `json:"at"`
    Document any       `json:"document,omitempty"`
}

type Reporter interface {
    Status() Report
}
```

`Report` 回答的是哪个版本在生效、最后收到的是哪个版本：

- `Applied` 是正在生效的版本。值为空表示生效的是 source 的空文档。
- `Seen` 是最后收到的版本。推送被拒绝以后，它和 `Applied` 就不一样了。
- `State` 在应用成功后是 `ready`，在被拒绝后是 `failed`。
- `Error` 是被拒绝的原因，只在 `State` 为 `failed` 时有值。
- `At` 是最后一次尝试应用的时间。
- `Document` 是正在生效的文档。推送被拒绝以后，它停在上一份好的文档上。

根的中心实现了 `Reporter`。actuator 打开时，`starter-actuator` 收集所有的 `Reporter`，提供两个端点：

- `GET /governance` 返回 `{"roots":[...]}`，报告按根名排序。查询参数 `doc=1` 或 `doc=true` 会带上每份报告的 `Document`。查询参数 `root=<name>` 只返回一个根。没有治理根的进程返回 `{"roots":[]}`。
- `GET /refresh` 把各个根和动态配置项列在一起。

## 9. 日志

这个包的日志用的是应用默认的 tag。

| 文案 | 级别 | 出现的时机 |
| --- | --- | --- |
| `<name>: config applied` | Info | 根应用了一份文档。 |
| `<name>: config apply failed` | Error | 根拒绝了推送来的一份文档。 |
| `file source: reload failed (keeping last good config)` | Error | 重新加载时文件读取或解析失败。 |
| `file source: no consumer subscribed; ...` | Warn | `Run` 启动时还没有根订阅。 |
| `file source: create watcher failed` | Error，由 `Run` 返回 | fsnotify 创建不了监听器。 |
| `file source: watch <dir> failed` | Error，由 `Run` 返回 | 目录加不进监听器。 |
| `file source: read <path> failed` | Error，由 `NewFileSource` 返回 | 文件读取失败。 |
| `source <name>: parse failed` | Error，由 `Parse` 返回 | reader 解析不了字节。 |
| `source <name>: bind failed` | Error，由 `Parse` 返回 | 文档绑定不成 `T`。 |
