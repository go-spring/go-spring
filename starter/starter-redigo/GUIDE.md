# starter-redigo 使用指南

本文只回答一个问题：本仓库为什么只保留 redigo 这一个 Redis driver。配置和用法见 [README](README_CN.md) 与 [USAGE](USAGE_CN.md)。

## 为什么只保留 redigo driver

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
