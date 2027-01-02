# starter-cassandra 使用说明 — 参考手册

详细使用参考。总览见 [README_CN.md](README_CN.md)。所有行为声明均已对照 starter 源码
（`starter.go`、`config.go`、`client.go`、`driver.go`、`health.go`）与可运行的
[examples/basic/](examples/basic/)（check.sh 自断言冒烟）核对，方括号内为 file:line 抽查点。
**CQL 语义与 gocql API 属于 [gocql 官方文档](https://pkg.go.dev/github.com/gocql/gocql)**
（ScyllaDB 说同一套原生协议，一个 starter 通吃 [config.go:28-31]）——下文只写 go-spring
的增量。

**激活**：任一 `spring.cassandra` key（模块为 `OnProperty("spring.cassandra")` 前缀
匹配 [starter.go:81]）。前缀即实现名，每个 `spring.cassandra.<name>` 条目由
`conf.BindEach` 直接绑定——没有 `backend` 判别字段。每个条目创建一个名为 `<name>` 的
`*StarterCassandra.Client` bean（包内私有持有 `*gocql.Session`）[starter.go:91-97]，
`health` 为 true 时再注册名为 `cassandra:<name>` 的健康指示器 [starter.go:102-108]。

---

## 1. 完整工程示例

一个集群两个实例：读写都走带防护的 `Query`/`Exec` 路径，外加探活/指标/trace。
文件树：

```
demo/
├── go.mod
├── main.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖，模块名沿用 examples/basic/ 的 go.mod 布局）：

```
require (
    github.com/gocql/gocql          latest   // starter 传递引入
    go-spring.org/spring            v1.3.x
    go-spring.org/starter-cassandra latest
    go-spring.org/starter-actuator  latest   // 可选：readiness + /metrics
    go-spring.org/starter-otel      latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-cassandra"
    _ "go-spring.org/starter-otel"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** —— 注入 wrapper；写与读都走带防护的路径：

```go
package service

import (
    "context"

    "go-spring.org/starter-cassandra"
)

type Service struct {
    // 始终用 wrapper 类型 *StarterCassandra.Client。裸
    // *gocql.Session 包内私有；Query/Bind 与 NewBatch 返回带防护的 wrapper，
    // 其余 session 方法（Close、SetConsistency……）为显式委托。
    Main *StarterCassandra.Client `autowire:"a"`
    Raw  *StarterCassandra.Client `autowire:"b"` // 第二个实例，同一集群
}

func (s *Service) Run(ctx context.Context) error {
    // 有防护：breaker/limiter/fault。语句身份在此声明，span/指标/access log 由韧性层发射。
    if err := s.Main.Exec(ctx, "INSERT INTO demo.greetings (id, message) VALUES (?, ?) IF NOT EXISTS",
        1, "hello"); err != nil {
        return err
    }
    // 同样有防护 + 有声明：Client.Query 返回带防护的 wrapper（§2.3）——
    // Scan/Iter/ScanCAS/MapScan... 全部过治理执行器。
    var msg string
    return s.Main.Query("SELECT message FROM demo.greetings WHERE id = 1").
        Scan(ctx, &msg)
}
```

**conf/app.properties** —— 上面实际用到的完整配置面：

```properties
# --- 实例 "a"：默认一致性级别、无认证（与本地容器一致）
spring.cassandra.a.hosts=127.0.0.1
spring.cassandra.a.consistency=local-quorum

# --- 实例 "b"：同一集群，预选 keyspace
spring.cassandra.b.hosts=127.0.0.1
spring.cassandra.b.keyspace=demo

# --- actuator + otel ------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
```

**验证**（先起 Cassandra —— 用 [examples/basic/ 的 docker-compose.yml](examples/basic/docker-compose.yml)
`docker compose up -d`，Cassandra 5、端口 9042；启动很慢，check.sh 以
`cqlsh -e "DESCRIBE CLUSTER"` 最长等 240 秒）：

```bash
go run .                          # 集群不可达时启动失败（gocql 在 CreateSession 即连接）
curl -s :9370/readyz | jq .       # components 含 "cassandra:a"、"cassandra:b"
curl -s :9370/metrics | grep -E 'db.client.(operation.duration|attempt.duration|active_requests)'
grep _app_cassandra_access app.log | tail -3   # 每次 Exec 一条记录
docker exec -it cassandra-example cqlsh -e "SELECT * FROM demo.greetings"
```

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-cassandra
  └─ gs.Module(OnProperty("spring.cassandra"))：任一 spring.cassandra key 存在即触发 [starter.go:81]
        └─ conf.BindEach(p, "${spring.cassandra}", ...)
              → 每个 <name> 条目一份 Config
              ├─ Provide(newClient, gs.ContextArg(),
              │            gs.ValueArg(name),
              │            gs.ValueArg(c),
              │            gs.TagArg(c.Driver)).Name(<name>)
              │       （*outbound.Runtime 是第 4 个参数，按类型注入）
              │       .Destroy((*Client).Close) [starter.go:91-97]
              └─ health=true 时 Provide 名为 "cassandra:<name>" 的 health.Indicator，
                  按名注入上面的 client（TagArg）[starter.go:102-108]

gs.Run()
  ├─ 构造 newClient [starter.go:132]：
  │     条目解析出的 Driver bean：先看条目 ${driver}，
  │     再看 spring.cassandra.default-driver，都没有则取容器中唯一的 Driver bean
  │     （内置 DefaultDriver 始终注册 [starter.go:71]；"唯一"仅当它只有一个时成立——应用自己注册后
  │     两处都没写 → "found 2 beans" 启动报错；写了不存在的 bean 名则启动失败）→
  │     driver.CreateClient(ctx, name, c, runtime) 返回 *Client
  │     （session + 身份 + 治理）：NewClient 设
  │     exec = runtime.ExecutorFor("cassandra", serviceLabel, nil, cfg.TimeoutRetry)
  │     （serviceLabel 优先 service-name，否则 hosts[0] [client.go:122-139]），
  │     由注入的 *outbound.Runtime 组装观测、治理与故障注入层 —— 构造期 exec 链即就绪
  ├─ 仅 ping=true：fail-fast 探活——newClient 调 HealthCheck [starter.go:168-176]，一条 system.local 查询直达裸 session
  ├─ readiness：indicator 委托 HealthCheck 查询 system.local [health.go:30-33]
  └─ SIGTERM → Close [client.go:197-201]：exec.Close → session.Close
```

没有 `Init` 钩子：`NewClient` 在 driver 装配期即固定 client 身份并应用注入的 runtime 的治理，
`newClient` 返回时 bean 已完整。由于治理在构造期应用、先于探活，因此探活失败会销毁一个已受治理的
client（`Close`），不会泄漏执行器。

非法 consistency 在绑定期就被 expr 拒绝，集群不可达则在构造期失败——进程绝不会
带着一个死掉的 Cassandra 进入 serving。

### 2.2 fail-fast 探活语义

`newClient` 在 `ping=true` 时以一次探活收尾——即 `HealthCheck`（`health.go:30-33`），该模块唯一的探活实现：
它在裸 session（`client.session`）上执行
`SELECT release_version FROM system.local` 扫进弃用变量，由 `newClient` 于 [starter.go:168-176] 调用，
只受 `ping-timeout` 约束（`timeout` 是治理预算，不兜底探活）。
Actuator 指示器的探针委托同一个 `HealthCheck`。探活直达裸
session 是有意为之——它是连通性检查、不是业务流量，不开 span、不耗 limiter/breaker 额度。
失败则销毁 client，并以 `failed to reach cassandra cluster 127.0.0.1`
（走服务发现时为 `failed to reach cassandra service <name>`；没有方括号）中止启动。
探活一回合验证协议版本、认证与集群状态——与运行期健康指示器同一
条查询。探活为 opt-in——只有实例置 `ping=true` 才执行。它并不让启动期连通变成可选：
gocql 的 `CreateSession` 已经连接并探测协议，建连默认使用 gocql 自身的 11s 超时
（配置了 `connect-timeout` 时 starter 会把它静态映射到 gocql 的 `ConnectTimeout`）；
所以集群不可达时无论是否开 `ping`，构造期都会失败或阻塞；`ping=true` 是在其上增加一次由
`ping-timeout` 约束、由 starter 发起的显式 `HealthCheck`。

### 2.3 哪些操作有/没有插桩 —— 逐操作走读

gocql 不提供可拒绝的中间件，因此防护落在 query 对象
本身：`Client.Query`/`Client.Bind` 对应裸 session 同名方法、返回带防护的 `*Query`
wrapper [query.go]，其执行方法全部过守卫 + 执行器。`Client.Exec` 是该 wrapper 上的
薄别名（`Query(stmt, values...).Exec(ctx)` 的便捷写法）。所有语句执行方法——`Exec`、`Iter`、`Scan`、
`ScanCAS`、`MapScan`、`MapScanCAS`——无需调用点 opt-in 即有防护+声明。自定义执行由 driver
在 client 装配完成后通过 `Client.SetQueryWrapper` / `Client.SetBatchWrapper` 安装：wrapper 收到默认链头，
必须返回委托给它的层，执行器仍在下面照常工作。

`Client.Exec(ctx, stmt, values...)` / `Client.Query(...).Exec(ctx)` [client.go, query.go]：

1. `GuardQuery` 构造该语句的身份（`chain.DBOp`）：span 名 `exec`、
   `db.system`/`db.operation` 标签、有界的 `db.statement` 明细（截断到 512 字节）。
   该 operation 被**显式**传给 executor，而非挂到 ctx 上。
2. `GuardQuery` 随后向治理执行器申请许可 —— limiter/breaker 作用于
   service label：走服务发现的条目为 `cassandra:<service-name>`，否则为
   `cassandra:<hosts[0]>`（按实例 [client.go:122-139]）。拒绝时语句**根本不会执行**。resilience manager 必填——容器始终提供，
   客户端绝不会在没有治理的情况下被组装：不存在 unmanaged/仅观测的兜底。
3. 驱动语句带着本次调用的 ctx 执行（经 wrapper 私有的 `*gocql.Query`）—— 预编译缓存
   与实例配置的默认一致性级别；驱动自身的重试策略保持未设置，因为重试只归治理层。
   是否允许治理层重试由 wrapper 按终端决定：读终端（`Iter`/`Scan`/`MapScan`）按配置策略重试；
   `Exec` 写默认不重试，只有 `Idempotent(true)` 或实例 `retry-writes=true` 显式放开才重试；
   CAS（`ScanCAS`/`MapScanCAS`）与 batch 从不重试。
4. 调用返回后，观测层（`observe.WrapClientExecutor`，链上唯一发射点）记录调用级时长直方图、按尝试发射
   `db.client.attempt.duration`、回落 in-flight、结束 span、输出 access-log 行
   （ok/error 状态；错误原样保留 gocql 错误——这里没有「nil 视作成功」的
   特判）。无 starter-otel 全局件时 span/metric 为 no-op；access log 恒输出。

batch（`Client.NewBatch(...).Query(...).Exec(ctx)` / `ExecCAS` / `MapExecCAS`）与语句走
同一个执行器，作为一次受治理调用：op 为 `batch`、statement 为空（batch 是多条语句，
没有哪一条能代表整个 batch），每轮的 ctx 挂在驱动 batch 的浅拷贝上。batch 与 `Query`
一样是策展句柄：驱动 batch 私有，配置方法（`Consistency`、`SerialConsistency`、
`WithTimestamp`）都返回 wrapper；自定义层在 client 上一次性配置（`Client.SetBatchWrapper`，
`func(InnerBatch) InnerBatch`），应用于该 client 的每一条 batch 链——链本身私有，
构造后不可替换。wrapper 的配置方法（`Consistency`、`SerialConsistency`、`PageSize`、
`PageState`、`WithTimestamp`、`Idempotent`）都返回 wrapper 自身，链式调用不丢防护。
其中 `Idempotent(true)` 与实例级 `retry-writes=true` 都是 `Exec` 允许治理层重试的开关；batch 没有幂等开关，所有终端都不重试。
策展集合之外不再转发任何方法，驱动语句包内私有：不存在绕过治理的逃生口。

`Iter` 返回 `(*Iterator, error)`：首屏和普通语句一样过链，之后每一页都是一次**独立的治理调用**
——gocql 的自动翻页已关闭（`PageState`），不存在后台未受治理的请求。因此翻页被完整覆盖：
每页一次限流计费、熔断采样、重试（页读幂等）、超时与 span/指标。首屏被拒绝时返回 nil 迭代器
+ 错误；后续页失败从 `Scan`（false）和 `Close` 暴露。`*Iterator` 的公开面是
`Scan`/`Close`/`Columns`/`NumRows`，`Iter` 传入的 ctx 约束整段迭代。`ExecCAS` 返回的迭代器
仍是驱动原始页：CAS 是单个响应，不是流。
只要从 `Client.Query`/`Client.Bind`/`Client.Exec`/`Client.NewBatch` 出发，读、写、batch 都有
breaker/limiter/metrics/access-log。

`Exec` 的分层顺序（由外向内）：观测层（`observe.WrapClientExecutor`：语句的 span、调用级/尝试级
直方图、outcome 计数与 access log —— 它读取守卫层声明的 operation）→
resilience 执行器（`resilience.Manager.Wrap`：限流/熔断/重试核心，并接收实例的静态
`TimeoutRetry` 基线）→ 故障注入器（`fault.Manager.WrapClientExecutor`，cassandra 的
picker 为 nil）→ gocql。故障注入器包裹的是核心执行的那个操作函数，因此注入故障与
breaker 拒绝都会走完重试/熔断/超时并被计数和记录。

### 2.4 Driver 构造缝

`Driver.CreateClient(ctx, name string, Config, runtime *outbound.Runtime) (*Client, error)` 拥有完整 session
装配 —— hosts、代理地址转换、PasswordAuthenticator、一致性级别、CQL 版本、TLS [driver.go:86-153] ——
并在构建期应用 runtime 的治理，返回已完整的 `*Client` wrapper（身份与治理均经 `NewClient` 固定
[driver.go:148-153]）；只有启动探活留在 starter 生命周期里（`newClient`）。内置
`DefaultDriver` 把 `HostSelectionPolicy` 设为 `TokenAwareHostPolicy(RoundRobinHostPolicy())`
（token-aware，回退 RoundRobin）；自定义 Driver 可以替换它。session 装配是
**容器 bean**：starter 无条件注册内置的 `DefaultDriver`（`starter.go:71`）——没有可选 bean，
也不存在回退到它一说。公司/伞包 starter 也可以提供自己的 `Driver` bean
（`gs.Provide(func() StarterCassandra.Driver{...})`，因为是 bean，可在装配期注入从配置
文件绑定的配置）；须给它起名（`.Name("scylla")`），再用配置说明哪些条目经它构建，有
两个位置：`spring.cassandra.default-driver=scylla` 作用于所有自身 `driver` 留空的条目——
"我们的 Cassandra client 全走我们的 driver"一行写完，通常放在公司基线配置里——而
`spring.cassandra.<name>.driver` 只覆盖单个条目（`driver=DefaultDriver` 退回内置实现）。
两处都留空时取容器中唯一的 `Driver` bean，因此应用的 bean 与内置 bean 并存后留空即歧义
报错——容器不会替用户挑一个。继承就是 `driver` tag 自己的默认值
（`${driver:=${spring.cassandra.default-driver:=}}`），由绑定器解析，starter 里没有任何代码做这件事；
启动日志为每个实例如实打出绑定后的 `driver`。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.cassandra.<name>.` 之下。前缀即实现名，每个条目都是一个实例，经
`conf.BindEach` 按实例绑定（构造参数的 `Config`），不是 starter-Pool 的绝对属性规则。
没有 `backend` 判别字段。

### 3.1 连接与 session

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `driver` | string | `""` | 按名指定装配该实例的 Driver bean。留空则取 `spring.cassandra.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后两处皆空即歧义报错，须写明用哪个 bean。 | 拼错 → 启动失败。存在多个 `Driver` bean 而两处皆空 → 启动歧义报错（`found 2 beans for tag "" and type ...`）。 |
| `spring.cassandra.default-driver` | string | `""` | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错（`not a simple value`）。 |
| `service-name` | string | `""` | 走进程内服务发现：构造期解析得到 session 的接触点（只跳过 disabled 端点；健康与权重交给 gocql ring），之后拓扑由 gocql 从 gossip 维护。这是种子解析，不是负载均衡：直连模式的接触点构造期固定，节点更替归 ring；入口地址要变就用 proxy 模式，那里入口在每次拓扑刷新时重新解析。mesh 模式下被忽略（sidecar 拥有发现）。 | 配了 `service-name` 却没配 `discovery`、后端不存在、或解析不到可用端点 → 启动失败。 |
| `discovery` | string | `""` | 解析 `service-name` 的发现后端 bean 名（由 discovery starter 注册，如 `static`）。`service-name` 存在时必填，无家族级兜底。 | 缺 → 启动失败。 |
| `scheme` | string | `""` | 按传输 scheme（如 `tls`）收窄发现结果。仅在 `service-name` 设置时生效。 | 无匹配端点 → 解析为空 → 启动失败。 |
| `hosts` | list | — | 初始接触点；条目可带 `:port`（省略时用 `port`）；driver 自此发现集群其余节点。`service-name` 未设时必填（两者同设时发现优先、`hosts` 被忽略并告警；mesh 模式相反）。 | 两个来源都没设 → 绑定校验报错，启动失败。 |
| `port` | int | `9042` | 条目省略端口时使用的端口，同时作用于 `hosts` 与代理入口，并传给 gocql 的 `ClusterConfig.Port`。显式 `host:port` 优先。 | 不在 1..65535 → 绑定报错。 |
| `proxy` | bool | `false` | 声明唯一接触点是代理（VIP/网关/Stargate）而非节点：gocql 从 gossip 发现的每个地址都改写到它。静态值，运行期不变。要求接触点恰好一个——一条 `hosts` 或一个解析结果。入口在每次拓扑刷新时重新解析（发现快照读，或 DNS 走 `proxy-dns-ttl` 缓存、不会退化成按节点逐个查询），运行期变化无需重建 session 即可收敛。选点跟随 Driver 的 `HostSelectionPolicy`（默认 token-aware，回退 RoundRobin），proxy 不改变选点策略。 |
| `proxy-dns-ttl` | duration | `30s` | 代理域名解析结果的 TTL：既限制每次刷新的 DNS 压力，也决定 DNS 切换多快收敛。discovery 来源不在此缓存——新鲜度归后端。`0` 关闭缓存（每次翻译都重新解析）。 | 负数 → 绑定报错。 |
| `proxy-resolve-timeout` | duration | `1s` | 单次代理入口解析的预算（DNS 查询或 discovery 快照读）。运行在 gocql 拓扑刷新上，不在语句路径。 | `0` 或负数 → 绑定报错。 | proxy 模式下接触点多于一个 → 启动失败。 |
| `keyspace` | string | — | session 默认 keyspace。留空则以无 keyspace 连接（比如先跑 `CREATE KEYSPACE`）。 | 名字错 → 每条带 keyspace 的语句报 "Keyspace … does not exist"。 |
| `username` / `password` | string | — | 两者都设 → `gocql.PasswordAuthenticator`（[driver.go:104-106]）；都空 → 无认证。⚠ 成对强制：只设其一 → 启动报 "username and password must be set together"（[config.go:184-195]）。 | 只设一个 → 启动失败。 |
| `consistency` | string | `local-quorum` | session 默认一致性级别；绑定期由 expr 精确匹配枚举 `any\|one\|two\|three\|quorum\|all\|local-quorum\|each-quorum\|local-one`（[config.go:130]），无 kebab/camel 变体；合法值经 `parseConsistency` 映射为 gocql 常量（[driver.go:207-231]）。 | 拼错 → 绑定校验报错并列出合法值（到不了 driver 的 `unknown consistency` 分支）。 |
| `timeout` | duration | `0` | 治理预算：一次受治理调用的总时间（含重试与退避），作为 ctx 截止时间传给 gocql；`0` 采用保守下限 `3s`。实际查询还受 gocql 自身默认 11s 查询定时器上限约束（短于 11s 的预算先生效）；该预算不作用于 `ping` 探活。 | 过小 → 慢查询在治理预算处失败。 |
| `connect-timeout` | duration | `0` | 治理连接预算：给在拨号点读取本轮 ctx 的客户端使用。gocql 拨号不读 `RoundFrom`，所以 `DefaultDriver` 在值 `> 0` 时把它静态映射到 `cfg.ConnectTimeout`，约束 gocql 建 session 与后续拨号/重连的连接建立；`0` 留给 gocql 默认的 11s（治理层对 `0` 采用的保守下限 `1s` 不作用于 gocql 拨号）。 | `> 0` 时 gocql 建连按该值超时（过小 → 握手慢的集群启动失败）；`0` 仍是 gocql 默认 11s。 |
| `retry-writes` | bool | `false` | 允许 `Exec` 无需逐条 `Idempotent(true)` 即可按重试策略重试；CAS 与 batch 仍从不重试。 | 默认 `Exec` 不重试；设为 true 后重复执行由配置者负责。 |
| `retry.max-retries` | int | `0` | 首次失败后的额外尝试次数；`0` 表示不重试；仅对允许重试的调用生效（读查询、`Idempotent(true)` 或 `retry-writes=true` 的 `Exec`）。 | — |
| `retry.initial-interval` | duration | `0` | 第一次重试前的退避；`0` 禁用退避。 | — |
| `retry.multiplier` | float | `0` | 退避的指数增长因子；`0` 与 `1` 都表示固定间隔。 | — |
| `retry.max-interval` | duration | `0` | 增长后退避的上限；`0` 不设上限。 | — |
| `retry.randomization-factor` | float | `0` | `[0,1)` 的抖动比例；`0` 无抖动。 | — |
| `retry.retry-budget` | int | `0` | 同一执行器同时在途的重试尝试上限；`0` 不限。 | — |
| `cql-version` | string | `3.0.0` | 传给 gocql 的 CQL 方言版本。 | 与服务端不匹配 → 握手报错。 |
| `tls.enabled` | bool | false | 开启整个 `tls.*` 组；映射 `gocql.SslOptions` [driver.go:132-143]。 | — |
| `tls.ca-file` | string | — | CA 路径（`CaPath`）。⚠ 除非 `insecure-skip-verify=true`，校验时必填。 | 缺 CA 且开校验 → 启动握手失败。 |
| `tls.cert-file` / `tls.key-file` | string | — | 客户端证书/私钥路径（双向 TLS）。⚠ 必须成对。 | 只配一个 → 握手失败。 |
| `tls.server-name` | string | — | 与 host 不同时的 SNI/校验名。 | 用 IP + 证书 CN 不一致 → 校验失败。 |
| `tls.insecure-skip-verify` | bool | false | 跳过主机校验（`EnableHostVerification = !值`，[driver.go:141]）。 | 生产开 = TLS 对 MITM 敞开。 |
| `ping` | bool | `false` | 显式启动连通探活：true 时构造期扫一次 `system.local`（`HealthCheck`），不可达则启动失败。默认关闭，但 gocql 建 session 时已经连接并探测协议；`ping` 只是在其上增加一次受 `PingTimeout` 约束的探活。 | `ping=true` 且集群已挂 → 启动报 "failed to reach cassandra cluster …"。 |
| `ping-timeout` | duration | `1500ms` | `ping` 启动探测的预算：TLS 握手、鉴权与一个最简请求。只在握手确实慢时调大；探活预算只受本键约束（`timeout` 不参与探活），它不会放宽 gocql 自身的建连超时。 | 太小 → 握手慢的后端启动失败；太大 → 后端宕机时启动缓慢。 |
| `health` | bool | `true` | 本实例是否贡献 `health.Indicator`（名 `cassandra:<name>`）供 actuator 就绪/启动探测。置 false 可把该实例排除在聚合健康报告之外。 | `health=false` → `/readyz` 无 `cassandra:<name>` 组件。 |

`timeout`、`connect-timeout` 与 `retry.*` 来自内嵌的 `resilience.TimeoutRetry`，是该实例的静态治理基线；下发规则优先，未配置的 timeout/connect-timeout 按字段取保守下限 3s / 1s。`connect-timeout` 配置为正数时还会被 `DefaultDriver` 静态映射到 gocql 的 `ConnectTimeout`（gocql 拨号不读治理轮次 ctx）。`retry.*` 是重试的唯一来源（gocql 自身的 RetryPolicy 未设置）：配置后只作用于允许重试的调用——读终端（`Iter`/`Scan`/`MapScan`）与显式 `Idempotent(true)` 的 `Exec`——对协议临时错误（unavailable、overloaded、bootstrapping、read/write timeout、read/write failure）和传输错误生效；默认 `Exec` 写、CAS、batch 一律不重试（`resilience.NoRetry`），客户端判定错误、CAS write unknown 与 `ErrNotFound` 也不重试。

### 3.2 观测

本 starter 没有观测类配置 key —— 插桩恒开启。也没有 `otel.*` key（与 starter-redigo
不同）：发射的信号直接搭 OTel 全局件；不 import starter-otel 则 span/metric 为 no-op。
地址来源类 key 在 §3.1（`service-name` / `discovery` / `scheme` / `proxy`），不在此节。

### 3.3 指标 / 日志字段参考（Exec 声明，韧性层发射）

- 指标：`db.client.operation.duration`（直方图，秒）与 `db.client.attempt.duration`
  （直方图，秒，每次下游尝试一条），以及 `db.client.active_requests`（UpDownCounter）
  —— 属性 `db.system=cassandra`、`db.operation`、`status`（守卫层声明；`status`
  与 `resilience.client.calls` 计数由发射器补充）。
- access log：tag `_app_cassandra_access`（`log.RegisterAppTag("cassandra","access")`），
  每次 Exec 一条，走韧性层的分级：错误 → Warn；成功且带语句参数（截断至 512 字节）
  → Debug；普通成功 → Info。
- span：名 `exec`，属性 `db.system` / `db.operation` / `db.statement`
  （语句截断至 512 字节）。

---

## 4. 验证与故障演练

### 4.1 经 actuator 看健康

```bash
curl -s :9370/readyz | jq .          # components 含 "cassandra:a"
docker stop cassandra-example        # indicator 重查 system.local → DOWN
curl -s :9370/readyz                 # 503
docker start cassandra-example
```

### 4.2 观察 Exec 路径

```bash
grep _app_cassandra_access app.log | tail -1
# db.system=cassandra db.operation=exec db.statement="INSERT ..." status=ok duration_ms=...
curl -s :9370/metrics | grep db.client   # 调用级/尝试级直方图 + active_requests
```

再验证 batch 路径：跑一次 `NewBatch(...).Exec(ctx)`，应看到 `db.operation=batch`、
`db.statement` 为空的一行。多页扫描（`Iter` 配足够小的 `PageSize`）**每页**都会新增
一条 access log、一个 span、一组指标 —— 每一页都是一次治理调用（§2.3）。

### 4.3 故障 / resilience 演练（需治理：配好规则源）

为 service `cassandra:127.0.0.1` 在 `spring.governance.*` 下配 breaker 或 limiter，压测 `Exec`
插入，观察拒绝以快速错误返回且语句**未执行**（Cassandra 侧无行），并有 resilience
发射器的 outcome 计数。运行期翻转策略 —— 执行器热生效，无需重启。注意 service label
取 `hosts[0]`（或 `service-name`）：首 host 相同的实例 `b` 与实例 `a` 共用同一个
breaker 桶；走服务发现的条目按服务名共用。

### 4.4 fail-fast 探活演练（`ping=true`）

```bash
docker stop cassandra-example && go run .   # 实例需 ping=true
# 启动中止："failed to reach cassandra cluster 127.0.0.1" —— 进程绝不进入
# serving。重启容器后同一配置正常启动。
# gocql 在 CreateSession 也会连接，所以 ping=false 时启动仍会失败或阻塞；
# 区别只在是否多一次受 ping-timeout 约束的显式 HealthCheck。
```

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动报 "failed to reach cassandra cluster" | hosts 不可达 / 凭证错误 / TLS 不匹配 | gocql 在 `CreateSession` 即连接；`ping` 探活仅在 `ping=true` 时执行（默认关闭，§2.2）。修连通性或认证；等 CQL 完全就绪（Cassandra 5 启动慢，check.sh 留 240s）。 |
| 启动报 "username and password must be set together" | 只配了成对校验的一边 | 两个都配或都不配 [config.go]。 |
| 绑定校验拒绝 `consistency` | `consistency` 拼错；绑定期 expr 先按枚举精确匹配校验 | 用九个合法值之一 [config.go:130]；启动流程不会到达 driver 的 `unknown consistency` 分支。 |
| Exec 无 span/metric | 未 import starter-otel | 发射的信号搭 OTel 全局件；import starter-otel（access log 仍会输出）。 |
| 完全没有 access log 行 | logger 级别过滤掉了 Debug/Info，或 `_app_cassandra_access` tag 被过滤 | 检查 logger 级别及其对 `_app_cassandra_access` tag 的过滤。 |
| breaker/limiter 永不触发 | 调用经别处拿到的 `*gocql.Session` 发出，绕过了 wrapper（wrapper 的驱动语句包内私有） | 语句和 batch 从 `Client.Query`/`Client.Bind`/`Client.Exec`/`Client.NewBatch` 出发（§2.3）。 |
| 两个实例意外共用一个 breaker | service label 是 `cassandra:<hosts[0]>`（或 `cassandra:<service-name>`）[client.go] | 设计行为（多 seed 折叠到首个 host；走服务发现的按服务名共用）；需要隔离就拆接触点列表或换服务名。 |
| Exec 可用但健康 DOWN | indicator 带自身 ctx 查 system.local；查权限/超时 | 看 /readiness 中该 component 的错误详情。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 21 个顶层 key（含 `tls` 组 6 个子键、`retry.*` 组 6 个子键） |
| 其中必填 | 无固定项 —— `hosts` / `service-name` 至少一个 |
| quickstart 前置外部依赖数 | 1（Cassandra） |
| 文档中"注意/坑"条数 | 4 |

设计嫌疑清单（审计台账 —— 沿自上一轮审计，仍然成立）：

- ~~只有 `Exec` 有防护/观测~~ 已修：带防护的 `*Query` 与 `*Batch` wrapper 覆盖常规
  语句与 batch 路径（§2.3），且 `Iter` 逐页走治理调用 —— 每页都是独立的
  限流/熔断/重试/超时/观测单元。
- service label 优先 `service-name`，否则 `hosts[0]`：多 seed 共享以首 host 为键的
  resilience 桶，走服务发现的按服务名共享。
- 健康指示器每实例默认注册（`health=false` 可关）；启动探活为 opt-in（`ping=true`）——即
  redigo 拆成 `health.enabled`/`startup-ping` 的那两个旋钮。
