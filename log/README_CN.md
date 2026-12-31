# Go-Spring Log 高性能日志库

<p>
<img src="https://img.shields.io/github/license/go-spring/log" alt="license"/>
<img src="https://img.shields.io/github/go-mod/go-version/go-spring/log" alt="go-version"/>
<img src="https://img.shields.io/github/v/release/go-spring/log?include_prereleases" alt="release"/>
<a href="https://codecov.io/gh/go-spring/log">
   <img src="https://codecov.io/gh/go-spring/log/graph/badge.svg?token=QBCHVEK97Q" alt="test-coverage"/>
</a>
<a href="https://deepwiki.com/go-spring/log"><img src="https://deepwiki.com/badge.svg" alt="Ask DeepWiki"></a>
</p>

[English](README.md) | 中文

> 项目已正式发布，欢迎使用！

**Go-Spring Log** 是专为 Go 语言设计的**高性能、可扩展**结构化日志库。它提供灵活的标签分类系统、上下文链路信息抽取、多级日志配置和多种输出方式，非常适合服务端应用开发。

## 特性

- **多级日志体系**：支持 `Trace`、`Debug`、`Info`、`Warn`、`Error`、`Panic`、`Fatal` 标准日志级别，满足开发调试和线上监控各种场景
- **结构化日志**：以键值对格式记录日志，天然支持 `trace_id`、`user_id` 等链路信息，便于日志系统聚合分析
- **原生上下文集成**：可配置从 `context.Context` 中自动抽取链路追踪信息（如请求ID、用户ID），自动附加到日志条目中
- **基于 Tag 的日志分类**：创新的标签系统，通过标签区分不同模块/业务线的日志，支持层级后缀通配符匹配，无需显式创建 logger 实例即可使用统一 API
- **插件化架构**：
  - **Appender**：支持控制台、普通文件、时间滚动文件多种输出目标
  - **Layout**：提供纯文本和 JSON 两种输出格式，满足不同场景需求
  - **Logger**：同时支持同步和异步日志，异步模式不阻塞业务主线程
- **灵活的滚动日志**：按时间间隔自动切割，支持自动清理过期日志，可将警告及以上级别日志分离到独立文件
- **性能优化**：使用缓冲池复用、日志事件对象池，最小化内存分配开销，基准测试中表现优异
- **动态配置重载**：支持运行时通过 `RefreshConfig` 重新加载日志配置，无需重启应用；配置文件的读取与解析由调用方完成
- **完善测试覆盖**：核心模块均有单元测试覆盖，保证稳定可靠

## 核心概念

### Tag（标签）

Tag 是本日志库的核心概念，用于对日志进行分类。通过 `RegisterTag` 注册标签后，配置中可以使用后缀通配符进行分组匹配（例如 `_app_request_*` 匹配所有 `_app_request_` 开头的标签）。

这种设计使得无需显式创建 logger 实例即可使用统一 API 打日志，即使第三方库也能以标准化方式输出日志。框架会根据标签自动匹配到最具体的 logger。

官方推荐三类前缀，覆盖绝大多数后端场景：

| 前缀 | 适用场景 | 示例 |
|------|----------|------|
| `_app_` | 应用生命周期与基础设施（启动、配置、连接池、熔断等） | `_app_startup` |
| `_biz_` | 业务流程与领域事件 | `_biz_order_create` |
| `_rpc_` | 外部依赖调用（数据库、缓存、MQ、下游服务） | `_rpc_redis_get` |

```go
// 按分类便捷注册标签
var (
  TagAppStartup     = log.RegisterAppTag("startup", "init")     // 应用启动阶段
  TagBizOrderCreate = log.RegisterBizTag("order", "create")   // 订单创建业务
  TagRpcRedisQuery  = log.RegisterRPCTag("redis", "query")    // Redis 查询 RPC
)
```

#### 什么时候注册自定义 tag

大多数用户并不关心日志 tag，这是有意为之：未配置的 tag 回落到 default logger，这是基线行为而非降级。
tag 不是模块身份标识，而是调控句柄。只有当你能回答"谁需要把这批日志和主日志分开单独调整"时，
才应该注册自定义 tag。具体原则：

1. **默认使用 `log.TagAppDef` / `log.TagBizDef`。** 一次性的装配、生命周期和错误日志——框架和 starter
   日志的绝大多数——都属于这里。不要因为"这是个模块"就注册 tag。
2. **只有需要独立调控的日志人群才注册自定义 tag**：访问日志（量大、需独立采样或落盘）、重试/熔断事件、
   后台中继任务、第三方框架桥接进来的日志（用 `RegisterRPCTag` 单独收口）。说不出谁会单独调它，就用默认 tag。
3. **注册的 tag 是公开的配置契约。** `logger.<tag>.*` 从此成为用户可见的配置面，必须写进文档（如 starter
   的 README）；没写进文档的 tag 不应该存在。
4. **框架代码不用 `log.TagBizDef`。** 框架的兜底是 `log.TagAppDef`；`TagBizDef` 是**业务**兜底，归应用。

命名：`subType` 用短技术/产品名（不加 `starter_` 或家族前缀——`_app_` 前缀已经表达了这层含义，且
4 段的长度预算很紧张）；可选的 `action` 给「比模块本身更窄」的日志人群命名。访问日志即便在模块内
只有它一个人群也照样带 `access`——运维要调的是这个「类」。不注册 tag 的模块（默认）把装配、生命周期
和一次性错误日志记在 `log.TagAppDef` 下；注册 `("<name>", "")` 只给运维会单独调的模块级人群
（后台 runner 输出、独立开关控制的调试轨迹），并且和其他配置契约一样写进文档（2026-12-31）。
同一家族按后端各挂一个 tag 时，家族放 `subType`、后端放 `action`——`("config", "apollo")`、
`("discovery", "nacos")`、`("governance", "etcd")`——不要把两者拼进 `subType`（如
`"discovery_nacos"`）；两种写法产出的 `_app_` tag 相同，拆开是为了各家族调用形状一致。

### Logger（日志处理器）

Logger 是实际处理日志的组件。不同标签可以匹配到不同 logger，每个 logger 可以独立设置级别和输出。

### 日志级别

支持 `Trace`、`Debug`、`Info`、`Warn`、`Error`、`Panic`、`Fatal` 七个级别。注意：`Panic`
和 `Fatal` 只是级别语义（表示"伴随 panic/致命错误的日志"），本库记录日志后**不会**主动
panic 或退出进程，是否终止由调用方决定。

logger 的 `level` 支持两种形式：

- 单级别：`DEBUG`，表示该级别及以上（如 `INFO` 等价于 `INFO~FATAL`）
- 级别范围：`DEBUG~INFO`，只输出落在区间内的日志，可用来做"只看 WARN 以下"之类的过滤

未配置任何 logger 时，默认级别为 `INFO`（可用环境变量 `GS_LOGGER_DEFAULT_LEVEL` 覆盖）。

### 调用方信息

每条日志自动附带调用方的文件名和行号。默认使用 `fast` 模式（按调用点缓存，结果与
`default` 一致但更快），可通过环境变量 `GS_LOGGER_CALLER_TYPE` 调整：

| 取值 | 说明 |
|------|------|
| `fast` | 默认。按调用点 PC 缓存定位结果，输出与 `default` 完全一致，更快 |
| `default` | 每次直接走 `runtime.Caller` 解析，无缓存 |
| `none` | 不采集调用方信息，性能最优 |

### 上下文字段抽取

你可以配置钩子函数从 `context.Context` 中抽取上下文数据并自动加入每条日志：

- `log.StringFromContext`：从 context 抽取一个字符串（如请求 ID），以独立段落展示
- `log.FieldsFromContext`：从 context 返回结构化字段列表（如 `trace_id`、`span_id`）

两个钩子都是包级函数变量，在进程启动时设置一次即可（接入 `starter-otel` 后会自动设为
写入链路追踪字段）。抽取的字段排在业务字段之前，每条日志都会触发调用，请保持钩子轻量、
尽量读缓存值。

#### 在调用链中附加字段

上面的钩子是进程级、单槽位的。要附加每请求的字段，把它们放到 context 上：

```go
// 此处以下的每条日志都会带上，包括框架自己打的行。
ctx = log.WithFields(ctx, log.String("user", u), log.String("tenant", t))
```

`WithFields` 是**向下流动**的：内层追加的字段，外层看不到。
`log.RootFields(...)` 铸的是链的**起点**：一个只携带所给字段的全新 root，给那些**开启**
一条路径的位置（后台 worker、watch 触发点）用，而不是去接续已有的链。它不继承任何上游字段，
所以字段不会跨调用累积。

```go
ctx := log.RootFields(log.String("trace_id", id), log.String("data_id", d))
```
若要在请求结束时打**一条**汇总行
（wide event 形态：handler 边执行边累积，最后一行承载结果），用 `Collector`——它是共享且可变的：

```go
// 在入口处：
ctx, col := log.NewCollector(ctx)
// 其下任意位置，包括业务代码：
log.Collect(ctx, log.String("order_id", id))
// 请求结束时：
log.Info(ctx, tag, col.Fields()...)
```

用这样的 context 打印的每条日志都会自动带上两个通道的字段——没有任何调用点需要显式声明，
这正是**框架自己打的日志行同样能带上**的原因。字段在写入时快照，生命周期与 context 完全一致，
没有清理 API 需要调用。同名字段后者胜出，顺序为：`WithFields` 链 → `Collector` → `FieldsFromContext`。

`log.CarriedFields(ctx)` 把 `WithFields` 链读回来，供那些无法从源 context 派生的位置，
把它的字段搬运到另一个 context 上：

```go
// 把请求的字段搬到长生命周期的 context 上。
ctx = log.WithFields(appCtx, log.CarriedFields(reqCtx)...)
```

它只返回 `WithFields` 链：`Collector` 的字段绑定在装载它的那个请求上，不随之传递。

#### trace 身份与其 context 同寿

一个后台工作单元——一次 job 运行、一次 watch 触发的刷新、一次 resolve 或 weight 更新——就是一条**路径**。
每条路径从它起始的 context 上带一个 `trace_id`，于是它的每一行日志（包括框架自己打的）都能归回同一个故事。

一个单元能从父 ctx 继承的只有两样：**取消**与**字段**。判据全在这里，它决定该伸手拿哪个构造函数：

- **要取消，就派生**——`log.WithFields(parent, ...)` 并赋给新变量，id 铸在这上面。而且只能从这个单元的
  **监督者**派生，因为父子链正是监督者的"停"能到达这个单元的途径（调度器取消在途运行）。
- **只要身份，就起 root**——`log.RootFields(...)`，需要什么字段自己重新挂上去。不要仅为继承字段而从
  长寿命 ctx 派生：那等于把这个单元挂到一个比它活得久的 scope 上，正是"有界"的反面。`RootFields` 是
  一条**边界**，不是"手头没有 ctx"时的退路。

身份的寿命等于 context 的寿命，其余都由此推出：

- **铸在有界路径的起点。** 定时任务每跑一次得一个 id，跑一千次得一千个。id 靠**撑起一轮值得消歧的活**才挣得存在：
  多轮交错/并发，或者这一轮的行还有下游消费者接着写。**孤零零一条诊断行**不需要它——**启动阶段的 debug 轨迹**
  也不需要，哪怕它很长，因为它是顺序的、没有歧义：那里的 id 只是看起来像关联的噪声。反过来，**手上已有真 ctx
  时就用它**，不要伸手去够 `context.Background()`。
- **不铸在比这条路径活得更久的 ctx 上。** 应用根、调度器根、长生命周期循环的 ctx（discovery
  watcher、client 缓存的 ctx）活得比任何一轮都久，铸上去就是一个 id 盖住成千上万轮互不相关的活动——
  trace 泄露。这些 ctx 只放该对象恒定的字段。
- **代际不是路径。** 有界但可能很长的单元——领导任期、watch 重连代际——不铸：一个 id 盖住数小时的
  无关活动，什么也串不起来。
- **派生，不要写回。** 绝不把每轮的 ctx 赋给共享或长生命周期的变量；也不要把路径 ctx 存进 struct，
  或交给比这一轮活得更久的 goroutine。
- **有 span 的地方不铸。** 进程外路径已经带着 span 给的真 `trace_id`；手铸一个会让同一个 key 出现两个值。
  正确做法是把路径的恒定字段重新挂到 span 的 ctx 上。自己开 span 的单元同理——而当没装 tracer 时，那个 span
  拿不出任何身份，此时这个单元才自己命名自己。

本包只承载这个 id，不负责生成它：由调用方铸，用
[`randutil.Hex(16)`](../stdlib/randutil/README_CN.md) 得到 32 个十六进制字符——与 OTel TraceID 同宽。
空的 `RootFields()` 就是 `context.Background()`：一个纯起点，无字段也无身份。

## 日志 API

每个级别都要求一个 `msg` 字符串参数，后面跟字段。消息必须是**不带格式化动词的常量字符串**——
变量一律进结构化字段，绝不拼进消息。注意字段参数的形式分两档：

- `Trace` / `Debug` 接收**可选的惰性构造函数** `func() []Field`（变参：本次无字段可省略不传，
  也可传 `nil`；只取第一个，其余忽略）——级别禁用时闭包不执行、零分配，适合高频调试日志
- `Info` ~ `Fatal` 接收**现成字段** `...Field`——调用前字段已构造

```go
log.Debug(ctx, tag, "登录成功", func() []log.Field {
	return []log.Field{log.String("user_id", "10001")} // 级别禁用时不执行
})
log.Info(ctx, tag, "用户登录", log.String("user_id", "10001"))
```

`Error` 把错误作为独立参数：
`log.Error(ctx, tag, err, "处理订单请求失败", log.String("k", v))`；其余级别通过
`log.Err(err)` 字段传入。极少数确实需要格式化消息的场景（透传用户输入、桥接外部框架），
用 `log.Record` 配合 `log.Msgf(…)`——那是自定义场景的逃生通道，不是默认用法。

常用字段构造函数：

| 类别 | 函数 |
|------|------|
| 消息 | `Msg` / `Msgf` |
| 标量 | `Nil` / `Bool` / `Int` / `Uint` / `Float` / `String`（各带 `XxxPtr` 可空版本） |
| 错误 | `Err`（固定 `error` 键记录错误消息，nil 记 null） |
| 切片 | `Bools` / `Ints` / `Uints` / `Floats` / `Strings` |
| 复合 | `Reflect`（反射编码任意值）/ `Any` / `Array` / `Object`（嵌套字段）/ `FieldsFromMap` |

### 消息措辞

消息记录的是恒定的**事件描述**——模块或动作主体；一切变量值（key、path、id、backoff、计数、耗时）
都进结构化字段，绝不插进文本里：采样按 message 文本识别重复行，插值会让每次出现都看着像新的，
采样/去重即失效。这一点由 API 强制——`msg` 参数是纯字符串；`Msgf` 仅剩的合法场景是内容天然动态的
文本（透传用户输入、打印对端返回原文、桥接外部框架的任意值），且只能经 `log.Record` 使用。结构化
不等于丢人话：`log.Warn(ctx, tag, "加载配置失败", fields...)` 的消息仍要写成能读的人话。

措辞按事件的时间态分类，句式各自统一：

| 时间态 | 句式 | 示例 |
|--------|------|------|
| 即将动手 | 动词原形 | `start ...` |
| 正在动手 | 进行时 | `creating rocketmq client`、`loading nacos config` |
| 搞完了（动作结果类） | 动词原形 + `success` | `load vault config success` |
| 搞完了（状态变迁类） | 保留状态句 | `election: became leader`、`nats connection closed` |
| 失败 | 动词短语 + `failed` | `create apollo client failed` |
| 跳过 | `skip` 开头 | `skip ...` |

`success` 与 `failed` 必须成对可 grep，动词须与该模块自己的失败消息配对（`create ... failed` 配
`create ... success`，不机械用 `init`）。连接/回路恢复与终态（`mqtt connected`、`watch recovered`、
`client closed`、`server stopped`）不加 `success`。进行时被明确接受——别一刀切改成原形。（2026-10-04）

最后：别为省几行包一层 logger 函数，`log.Warn` 把 caller skip 硬编码为 2，包装会让所有调用点都报成
包装器那一行。要么内联 `log.X`，要么用 `log.Record(ctx, level, tag, skip, ...)` 自算 skip。

### 字段约定

- **字段键名对齐可观测词汇。** 键名应与同名的 metric 属性 / span attribute 一致，让日志按字段直接
  join 到指标与链路。同一操作同时产 metric 和日志时，两者共用同一组键（`system` / `service` /
  `operation` / `status`）；键集中在一处定义、别在多处各写一遍——漂移的键是静默失效的 join。两侧
  前缀不一致时先按 metric 走，别发明第三个名字。（2026-09-16、2026-10-04）
- **同一作用域恒定的字段挂到 ctx 上。** 一个贯穿整个作用域的字段只挂一次，用
  `ctx = log.WithFields(ctx, ...)` 挂在作用域边界（config starter 的 `Load`、election 的 `serveTerm`、
  discovery watcher 的 `watchInformer`），不在每条日志行重复拼。一个函数里两个 ctx 分开命名（`ctx`
  本次调用 / `wctx` goroutine 生命周期），同组字段用同一 helper。接口没有 ctx 时在函数顶 mint 一次
  （`ctx := context.Background()`）并写明链的起点，不要每个 helper 各 mint。（2026-10-04）
- **用操作自己的 ctx 记日志。** 被 cancel 的 ctx 仍带链路标识，换成 `context.Background()` 会丢串联。
  只有确无 ctx 的后台循环才用 `Background`。

### 级别选择

关键动作节点（状态变迁、生命周期事件、跨边界动作）必有日志，区别只在等级——等级承载后果，字段承载维度：

- 高频成功 → `Debug`（默认关）
- 正常低频流转 → `Info`
- 异常可自愈/有降级，无需人介入 → `Warn`
- 需人介入 → `Error`

砍掉 `Debug` 等于排查时无现场——留着。（2026-09-24）

### 日志中的错误

- 生产代码 `log.Error` 禁传 nil（含测试）：状态推断/生命周期类告警也必须就地
  `errutil.Explain(nil, "<上下文描述>")` 构造成真 error 传入；nil 卫语句仅作第三方兜底。判定原则：
  「打印错误日志但是不给错误的原因就是扯淡」。（2026-10-04）
- `log.Any("error", err)` 逐步迁到 `log.Err(err)`，新代码一律用 `Err`。

## 输出格式

**TextLayout**（默认，`||` 分隔的纯文本）：

```
[INFO][2026-08-19T10:23:45.123][main.go:42] _app_def||event=user_login||user_id=10001||msg=用户登录成功
```

**JSONLayout**（日志聚合系统友好）：

```json
{"level":"info","time":"2026-08-19T10:23:45.123","fileLine":"main.go:42","tag":"_app_def","event":"user_login","user_id":10001,"msg":"用户登录成功"}
```

上下文字段（`StringFromContext` / `FieldsFromContext` 的产出）会排在业务字段之前，
两种格式下均如此。

## slog 集成

`SlogHandler` 让本包成为 Go 标准 `log/slog` 轨道的后端：通过 slog 输出的第三方库日志，
会进入与框架日志相同的 tag 路由、级别配置、layout 和上下文字段（trace_id）。

```go
// tag 必须在日志配置刷新之前注册（init 阶段）。
var tagSlog = log.RegisterAppTag("slog", "")

func main() {
    slog.SetDefault(slog.New(log.SlogHandler(tagSlog)))
    // ...
}
```

- 记录进入 handler 指定的 tag；过滤仍由该 tag 配置的 logger 决定，一套日志配置同时管两边。
- 级别按 slog 的相对偏移映射：`< Debug` → TRACE，`< Info` → DEBUG，`< Warn` → INFO，
  `< Error` → WARN，其余 → ERROR。
- 属性映射为类型化字段；group 用 `.` 扁平化（`http.method`）；`error` 属性映射为
  `log.Err`；duration/time 输出为 `5s` / RFC 3339。
- caller 取自 record 的 pc；上下文字段（trace_id）的注入与框架日志完全一致。
- 选项：`SlogLevel(func(slog.Level) Level)` 覆盖级别映射，
  `SlogGroupSeparator(sep)` 修改 group 分隔符。

适配器只做转换和转发，不在里面重新实现过滤或格式化，因此不存在第二处配置。

## 第三方适配

带自有日志接口的库通过独立的适配模块接入本管道，核心包只依赖标准库。
各适配模块把来源库的记录转换为 gs 字段后交给 `Record`（来源自带 file/line 时
用 `RecordAt`）；过滤和格式化仍由 tag 所配置的 logger 决定，一套日志配置同时管所有来源。

| 库 | 模块 | 入口 |
|---|---|---|
| `log/slog`（标准库） | 本包 | `SlogHandler(tag)` |
| [logr](../log/adapters/logr) | `go-spring.org/log/adapters/logr` | `logradapter.Logger(tag)` |
| [zap](../log/adapters/zap) | `go-spring.org/log/adapters/zap` | `zapadapter.Core(tag)` |
| [zerolog](../log/adapters/zerolog) | `go-spring.org/log/adapters/zerolog` | `zerologadapter.Writer(tag)` |
| [logrus](../log/adapters/logrus) | `go-spring.org/log/adapters/logrus` | `logrusadapter.Hook(tag)` |
| [grpclog](../log/adapters/grpclog) | `go-spring.org/log/adapters/grpclog` | `grpclogadapter.New(tag)` |
| [hclog](../log/adapters/hclog) | `go-spring.org/log/adapters/hclog` | `hclogadapter.Logger(tag)` |

context 只在来源库自带时才继承：slog 记录带 context，logrus 的 entry 有
`Entry.Context`，logr、zap、grpclog、hclog、zerolog 的调用不带 —— 因此这些来源的记录不会注入 trace_id。

## 安装

```bash
go get go-spring.org/log
```

## 快速开始

```go
package main

import (
  "context"
  "encoding/json"
  "os"

  "go-spring.org/log"
  "go-spring.org/stdlib/flatten"
)

func main() {
  // 配置从 context 抽取链路字段
  log.FieldsFromContext = func(ctx context.Context) []log.Field {
    return []log.Field{
      log.String("trace_id", "0a882193682db71edd48044db54cae88"),
      log.String("span_id", "50ef0724418c0a66"),
    }
  }

  // 从配置文件加载日志配置。文件的读取与解析由调用方完成：
  // 先解码成 map，再扁平化，最后交给 RefreshConfig。
  b, err := os.ReadFile("log.json")
  if err != nil {
    panic(err)
  }
  var m map[string]any
  if err := json.Unmarshal(b, &m); err != nil {
    panic(err)
  }
  if err := log.RefreshConfig(flatten.Flatten(m)); err != nil {
    panic(err)
  }

  ctx := context.Background()

  // 结构化日志：常量消息 + 字段
  log.Info(ctx, log.TagAppDef, "应用启动完成",
    log.String("version", "v1.0.0"),
  )
  log.Error(ctx, log.TagBizDef, err, "处理订单请求失败")
}
```

## 配置示例

Go-Spring Log 支持属性文件、JSON、YAML 等多种配置格式（由调用方解析成扁平属性 map 后传给 `RefreshConfig`，例如借助 `stdlib/flatten`）：

```properties
# 异步日志缓冲区大小
bufferSize=1000

# 定义文件输出器
appender.file.type=FileAppender
appender.file.dir=./logs
appender.file.file=app.log
appender.file.layout.type=JSONLayout

# 定义控制台输出器
appender.console.type=ConsoleAppender
appender.console.layout.type=TextLayout

# 根日志配置
logger.root.type=Logger
logger.root.level=INFO
logger.root.appenderRef.ref=console

# 给匹配的标签配置独立异步日志
logger.request.type=AsyncLogger
logger.request.level=DEBUG
logger.request.tag=_app_request_*,_rpc_*
logger.request.bufferSize=${bufferSize}
logger.request.onBufferFull=block
logger.request.appenderRef[0].ref=file
```

**配置说明**：
- `appender.xxx.type` - 输出器类型
- `logger.yyy.type` - 日志器类型
- `logger.yyy.level` - 日志级别范围，支持 `DEBUG`、`DEBUG~INFO` 格式
- `logger.yyy.tag` - 匹配的标签列表，支持后缀通配符
- `logger.yyy.appenderRef[n].ref` - 关联的输出器名称，可关联多个
- `logger.yyy.appenderRef[n].level` - 该输出器可选的级别过滤
- 支持 `${property}` 变量引用

### 内联配置表达式

`RefreshConfig` 还支持内联构造写法：键名以 `!` 结尾时，其值会被解析成 `Type { field = value }` 表达式并展开到该键下（去掉 `!`），等价于写 `type` 和点号键：

```go
err := log.RefreshConfig(map[string]string{
	"appender.console!":           "ConsoleAppender { layout = TextLayout {} }",
	"logger.root.type":            "Logger",
	"logger.root.level":           "INFO",
	"logger.root.appenderRef.ref": "console",
})
// appender.console! 展开为：
//   appender.console.type        = ConsoleAppender
//   appender.console.layout.type = TextLayout
```

- 只有 `log.RefreshConfig` 会展开 `!` 键；`log.Refresh` 和应用框架（`spring/gs` 配置）接收的是已经扁平的键。
- 值可以是带引号的字符串、标识符、数字或嵌套的 `Type { ... }` 表达式；展开后出现重复键会报错。
- 对 JSON/YAML/properties 文件解析出的 map，只要键以 `!` 结尾，同样适用。

### 常用配置项

各插件除 `type` 外的常用属性如下（未列出的即用默认值）：

**FileAppender / RollingFileAppender**

| 属性 | 默认值 | 说明 |
|------|--------|------|
| `dir` | `./logs` | 日志目录 |
| `file` | - | 日志文件名（必填） |
| `layout` | `TextLayout` | 格式化插件 |
| `interval` | `1h` | 滚动切割间隔（仅 Rolling，如 `24h`） |
| `maxAge` | `168h` | 旧日志最大保留时长，超期自动清理（仅 Rolling） |
| `syncLock` | `false` | 多 goroutine 写同一文件时建议开启（仅 Rolling） |

**Logger（SyncLogger / AsyncLogger）**

| 属性 | 默认值 | 说明 |
|------|--------|------|
| `level` | 全部 | 日志级别范围 |
| `tag` | - | 匹配的标签列表（root 以外的 logger 必填） |
| `bufferSize` | `10000` | 异步缓冲事件数，最小 100（仅 Async） |
| `onBufferFull` | `discard` | 缓冲区满策略：`block` / `discard` / `drop-oldest`（仅 Async） |

**TextLayout / JSONLayout**

| 属性 | 默认值 | 说明 |
|------|--------|------|
| `fileLineMaxLength` | `48` | 调用方"文件:行号"字段的最大展示宽度，超长截断 |

便利型 logger（`ConsoleLogger`、`FileLogger`、`RollingFileLogger`）内置输出器，直接在
logger 上配置 `dir` / `file` / `layout` 等同名字段即可；`RollingFileLogger` 额外支持
`separate`（WARN 及以上写入 `.wf` 文件）和 `async` + `bufferSize` + `onBufferFull`
（内置异步输出）。

## 内置插件

### Appender（输出器）

| 插件 | 说明 |
|------|------|
| `ConsoleAppender` | 输出到标准输出 |
| `FileAppender` | 输出到单个文件 |
| `RollingFileAppender` | 按时间间隔滚动切割文件，自动清理过期日志 |
| `DiscardAppender` | 丢弃所有日志 |

### Layout（格式化）

| 插件 | 说明 |
|------|------|
| `TextLayout` | 人类可读的纯文本格式 |
| `JSONLayout` | 结构化 JSON 格式 |

### Logger（处理器）

| 插件 | 说明 |
|------|------|
| `Logger` / `SyncLogger` | 同步日志处理器，在调用线程直接输出 |
| `AsyncLogger` | 异步日志处理器，后台线程处理输出，不阻塞业务。支持三种缓冲区满策略：`block`（阻塞等待）、`discard`（丢弃新事件）、`drop-oldest`（丢弃最旧事件） |
| `ConsoleLogger` | 快捷方式：直接输出到控制台的便利日志器 |
| `FileLogger` | 快捷方式：直接输出到文件的便利日志器 |
| `RollingFileLogger` | 快捷方式：时间滚动文件日志，支持错误日志分离 |
| `DiscardLogger` | 丢弃所有日志 |

**RollingFileLogger 特性**：
- 按指定时间间隔自动切割日志文件
- 自动清理超过最大保留天数的旧日志
- 支持 `separate=true` 将 WARN 及以上级别日志分离到独立的 `.wf` 文件，方便问题排查

## 性能对比

项目内置了与主流日志库（zap、logrus、zerolog、slog 等）的基准测试，本库在保持 API 简洁和扩展性的同时，性能表现优异。你可以执行以下命令查看对比结果：

```bash
go test -bench=. ./benchmarks/logs
```

## 环境变量

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `GS_LOGGER_DEFAULT_LEVEL` | `INFO` | 未配置任何 logger 时的默认级别，支持级别范围写法 |
| `GS_LOGGER_BUFFER_CAP` | `10KB` | 编码 buffer 回池上限，超过该大小的 buffer 直接丢弃 |
| `GS_LOGGER_CALLER_TYPE` | `fast` | 调用方信息采集模式：`fast` / `default` / `none` |

环境变量在进程启动时读取，运行期修改不生效；日志拓扑的运行期调整请使用 `RefreshConfig`。

## 自定义扩展

你可以通过实现 `Appender` / `Layout` 接口自定义输出目标与格式：

```go
type KafkaAppender struct {
	log.AppenderBase // 内置 Name / Layout 通用字段

	Topic string `PluginAttribute:"topic"`
	// ... 你的 Kafka producer
}

func (c *KafkaAppender) Start() error         { return producer.Connect() }
func (c *KafkaAppender) Stop()                { producer.Close() }
func (c *KafkaAppender) ConcurrentSafe() bool { return true }
func (c *KafkaAppender) Append(e *log.Event) {
	// 用 c.Layout 把事件编码后发送；不要在 Append 之外持有 Event
}

// 包 init 期注册，配置里即可使用 appender.kafka.type=KafkaAppender
func init() {
	log.RegisterPlugin[KafkaAppender]("KafkaAppender")
}
```

注意两点：

- `ConcurrentSafe` 返回 `false` 的 appender 只能挂在 `AsyncLogger` 下（由后台单线程
  串行写入）；声明为并发安全的 appender 也可用于同步 logger
- `Append` 不得修改或滞留 `Event` -- 它是池化对象，返回后随时被复用

### 编写第三方日志适配器

把其他日志库接入本管道的适配器有两个接缝：

- `Tag.Enabled(level)`：回答来源库自己的 enabled/verbosity 判断，不需要构建任何字段；
- `RecordAt(ctx, level, tag, file, line, fields...)`：来源库已经解析好 caller
  （zap/logrus 的 `Entry.Caller`、zerolog 的 `caller` 字段）时用它发射记录；如果 caller
  需要从调用栈推导，改用 `Record(ctx, level, tag, skip, fields...)` 并传入帧数。

## 架构设计

本库是 Go-Spring 的基础日志库，零业务依赖（仅依赖 `stdlib` 与标准库），被 `spring/` 与所有
`starter-*` 消费。设计目标：**可插拔、配置驱动、热路径单事件零分配**。

### 分层模型

一条日志从产生到落盘经过三层：

```
调用方                    配置（RefreshConfig）              输出
log.Info(ctx, tag, ...) → Tag → Logger → Layout → Appender
```

- **Tag**：调用侧唯一入口。业务代码只持有 `*Tag`，从不直接持有 `Logger`，因此配置刷新时
  框架可以原子地重新绑定 logger，调用方无感知。
- **Logger**：按 tag 匹配，独立设置级别与输出。
- **Layout / Appender**：格式化与输出目标，均通过 `RegisterPlugin` 注册，配置中的
  `type=JSONLayout` 等值即由此解析。

### 热更新机制

`RefreshConfig` 接收扁平属性 map，在内部完成解析后用原子指针整体替换全局 logger /
appender 集合：读端完全无锁，刷新瞬间不丢日志。同时 `Refresh` 会启动新插件、停掉被替换的
旧插件（实现 `Lifecycle` 即可参与）。配置文件的读取与解析由调用方完成，本库不绑定任何
配置格式。

### 性能设计

- **零分配字段构造**：主 API 接收 `func() []Field` 构造函数，级别被禁用的调用点不会为字段
  分配任何内存；不存在格式化版本——消息永远是常量字符串，变量一律走字段。
- **对象池复用**：日志事件与编码 buffer 均来自 `sync.Pool`，超过 10 KB 的 buffer 不回池
  （可用环境变量 `GS_LOGGER_BUFFER_CAP` 调整）。
- **字段值类型**：`Field` 为值类型，`Bool`/`Int`/`String`/`Msg` 等基础 helper 构造字段时
  无需额外分配 slice。

### 使用约束

- Tag 只能在包 init 阶段注册：首次 `RefreshConfig` 之后再调 `RegisterTag` 会 panic，
  这是原子替换契约的一部分。
- Tag 命名规则：3–36 字符，仅小写字母 / 数字 / 下划线，1–4 段；`RegisterAppTag` /
  `RegisterBizTag` / `RegisterRPCTag` 会自动生成符合规范的名称。
- 自定义 `Appender` 中不要在 `EncodeTo` 之外持有 `Field.Any` 切片或 `*bytes.Buffer`——
  它们是池化对象，随时会被复用。
- 本库只内置 console / file / rolling-file 三种 sink。Kafka、Loki 等远端输出请在各自
  starter 中实现 `Appender` 并注册，以保持本库零依赖。

## License

Go-Spring Log 基于 [Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0) 开源。
