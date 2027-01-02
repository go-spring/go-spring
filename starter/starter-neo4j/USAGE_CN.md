# starter-neo4j 使用说明 — 参考手册

详细使用参考。概述见 [README_CN.md](README_CN.md)。所有行为声明均已对照 starter 源码
（`starter.go`、`config.go`、`client.go`、`run.go`、`result.go`、`driver.go`、`health.go`）与
可运行示例（[examples/basic/](examples/basic/)、[examples/discovery/](examples/discovery/)、
[examples/driver/](examples/driver/)、[examples/governance/source.go](examples/governance/source.go)、
[examples/load/](examples/load/)、[examples/observability/](examples/observability/)）核对——文中方括号
为 file:line 抽查点。**Cypher 语义与 neo4j-go-driver API 属于
[驱动官方文档](https://neo4j.com/docs/go-manual/current/)**——以下只写 go-spring 的增量。

**激活条件**：出现任意 `spring.neo4j.*` key 即注册（模块为 `OnProperty("spring.neo4j")`
前缀检查）。`spring.neo4j` 前缀即实现名，因此每个 `spring.neo4j.<name>` 条目都是一个
实例，创建一个名为 `<name>` 的 `*StarterNeo4j.Client` bean，并附带名为 `neo4j:<name>`
的健康指示器。没有 `backend` 判别字段。

---

## 1. 完整工程示例

双实例（直连 + 连接池调优）、探针、指标/追踪、治理保护。文件树：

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
    github.com/neo4j/neo4j-go-driver/v5 v5.28.4
    go-spring.org/spring               v1.3.x
    go-spring.org/starter-neo4j        latest
    go-spring.org/starter-actuator     latest   // 可选：readiness + /metrics
    go-spring.org/starter-otel         latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-neo4j"
    _ "go-spring.org/starter-otel"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** —— 注入 wrapper，通过插桩接缝跑真实 Cypher：

```go
package service

import (
    "context"

    "github.com/neo4j/neo4j-go-driver/v5/neo4j"
    "go-spring.org/spring/gs"
    "go-spring.org/starter-neo4j"
)

type Service struct {
    // 恒为 wrapper 类型 *StarterNeo4j.Client。一律不内嵌：裸驱动只能经
    // Raw() 拿到，wrapper 及其交出的 Session/Transaction/Result 上的每个
    // 方法都受治理。按实例名注入（"graph"、"analytics"）。
    Graph     *StarterNeo4j.Client `autowire:"graph"`
    Analytics *StarterNeo4j.Client `autowire:"analytics"`
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            // 经 ExecuteQuery 写 + 读：neo4j.ExecuteQuery 的插桩版，接收
            // starter 的 *Client。整次查询是 ONE 受治理调用（span + 指标 +
            // 访问日志 + 保护）。
            _, err := StarterNeo4j.ExecuteQuery(ctx, s.Graph,
                "MERGE (p:Person {name: $name}) SET p.age = $age RETURN p",
                map[string]any{"name": "alice", "age": 30},
                neo4j.EagerResultTransformer)
            if err != nil {
                panic(err)
            }
            // 经 transformer 取单值结果。
            n, err := StarterNeo4j.ExecuteQuery[int](ctx, s.Graph,
                "MATCH (p:Person) RETURN count(p)",
                nil, neo4j.SingleResultTransformer[int]())
            _ = n // 1
            _ = err

            // 手写 session 代码同样受治理：NewSession 交出的是 wrapper 自己的
            // Session，其上每个调用（及它返回的 Transaction/Result 上的调用）
            // 都把驱动调用放进链。Close 是纯转发。
            sess := s.Analytics.NewSession(ctx, neo4j.SessionConfig{})
            defer sess.Close(ctx)
            _, err = sess.ExecuteWrite(ctx, func(tx *StarterNeo4j.Transaction) (any, error) {
                res, err := tx.Run(ctx, "MATCH (p:Person) RETURN p.name", nil)
                if err != nil {
                    return nil, err
                }
                _, err = res.Consume(ctx)
                return nil, err
            })
            _ = err
        }
    })
}
```

**conf/app.properties** —— 上述代码用到的完整配置面：

```properties
# --- 实例 "graph"：直连地址，其余走默认 --------------------------------------
spring.neo4j.graph.uri=bolt://127.0.0.1:7687
spring.neo4j.graph.username=neo4j
spring.neo4j.graph.password=password

# --- 实例 "analytics"：调优连接池，独立健康指示器 ----------------------------
spring.neo4j.analytics.uri=bolt://127.0.0.1:7687
spring.neo4j.analytics.username=neo4j
spring.neo4j.analytics.password=password
spring.neo4j.analytics.max-connection-pool-size=50

# --- observability（starter-otel：OTLP 导出 + prometheus）--------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.metrics.exporter=prometheus

# --- actuator：readiness 汇聚 neo4j:graph 与 neo4j:analytics ------------------
spring.actuator.addr=:9370

# --- 治理规则文件（不在 app.properties 里）-----------------------------------
# 规则放在 conf/{timeoutretry,breaker,ratelimit}.properties，各由一个
# source.FileSource bean 读取（见 examples/governance/source.go 与
# cloud/governance/capability/source 的 USAGE）；标签为 neo4j:<service-name|uri>。
```

**验证**（先启动 Neo4j —— `docker run -d -e NEO4J_AUTH=neo4j/password -p 7687:7687 -p 7474:7474 neo4j:5`，
或用 [examples/load/docker-compose.yml](examples/load/docker-compose.yml)）：

```bash
go run .                          # Neo4j 不可达时启动 fail fast（需 ping=true；默认关闭）
curl -s :9370/readyz | jq .       # components 含 "neo4j:graph"、"neo4j:analytics"
curl -s :9370/metrics | grep -E 'db.client.operation'   # 每次查询的 duration 直方图
grep _app_neo4j_access app.log | tail -3   # 每次受治理调用一条访问记录
cypher-shell -a bolt://127.0.0.1:7687 -u neo4j -p password \
  'MATCH (p:Person {name:"alice"}) RETURN p.age'        # 30
```

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-neo4j
  └─ gs.Module(OnProperty("spring.neo4j"))：出现任意 spring.neo4j.* key 即触发
        └─ conf.BindEach(p, "${spring.neo4j}", ...) → 每个 <name> 条目一份 Config
              （前缀即实现名，每个条目都是实例）
              ├─ Provide(newClient, ContextArg(), ValueArg(name), ValueArg(c),
              │         TagArg(c.Driver)).Name(<name>).Destroy((*Client).Close)
              └─ health=true 时：Provide health.Indicator，名 "neo4j:<name>"
                     （按名注入 wrapper；探针调 HealthCheck）

gs.Run()
  ├─ 构造 [newClient]：debug 日志记录创建 client；装配完成后 info 日志
  │     "create neo4j client success"，带脱敏后的配置 URI 与 service_name
  │   ├─ 条目 `${driver}` 选中的 Driver bean——内置 DefaultDriver 无条件注册；
  │   │  留空继承 spring.neo4j.default-driver，它也留空则取容器中唯一的 Driver bean
  │   │  （仅当只有内置 DefaultDriver 时成立；应用自己的 Driver 必须命名并显式指定，
  │   │  否则启动报歧义错）；指定的 bean 不存在则启动失败
  │   ├─ d.CreateClient(ctx, name, c, runtime)（auth + 连接池参数 + TLS）返回 *Client
  │   │  已完整——身份（session + 服务标签）与治理均已应用
  │   │  [DefaultDriver.CreateClient]；runtime 为注入的 *outbound.Runtime，
  │   │  交出 resilience/fault 权威（resilience manager 必填）。设置 service-name 且
  │   │  mesh 关闭时，driver 经 runtime.DiscoveryResolver(ctx, "neo4j", c.Discovery,
  │   │  c.ServiceName, c.Scheme) 解析 c.Discovery 指向的后端并跑 resolveSeed →
  │   │  选一个合格端点作为路由种子，地址拼进 URI host [driver.go]；同一个 resolver
  │   │  还喂给 driver 的 AddressResolver 兜底，种子主机挂掉后路由 client 可重新找回集群。
  │   │  不涉及 loadbalance 授权：种子不是每次调用的挑选
  │   ├─ [NewClient]：service = label.ServiceLabel("neo4j",
  │   │  ServiceName, URI) → runtime.ExecutorFor("neo4j", service, nil,
  │   │  cfg.TimeoutRetry)——受治理的 executor（observe 包 resilience 包 fault，
  │   │  picker 为 nil；见 [outbound.Runtime.ExecutorFor]）；runtime 始终存在
  │   │  （resilience manager 必填）
  │   └─ 仅 ping=true：fail-fast HealthCheck（直达裸 driver 的 VerifyConnectivity），
  │      受 ping-timeout 约束；失败时 Closed client，启动中止
  │      [newClient]
  ├─ readiness：指示器每次探测跑 [HealthCheck]
  └─ SIGTERM → [Client.Close]：chain Release（exec.Close）→ raw.Close(log.RootFields())
```

没有 `Init` 钩子：`newClient` 返回时 wrapper 已完整——治理在构造期（`NewClient`）内应用，
不是事后补打。因此探活失败会销毁一个已受治理的 client（`Close`），不会泄漏执行器。
```

**装配扩展点**：client 装配由 `Driver`（接口，`driver.go`）负责。公司/伞包 starter 可把
自己的 `Driver` 作为**具名容器 bean** 提供（`gs.Provide(func() StarterNeo4j.Driver{...}).Name("corp")`，
因为是 bean，可在装配期注入从配置文件绑定的配置）；`driver` 键指向它的每个实例都经它构建。
`CreateClient(ctx, name, c, runtime)` 接收注入的 `*outbound.Runtime`；发现后端由 driver 自行经
`runtime.DiscoveryResolver` 解析——该条目 `${discovery}` label 挂在 config 上
（没有家族级回退），因此不传入预解析的后端。starter 无条件注册内置
`DefaultDriver`——没有任何东西覆盖或取代它。每个实例用 `spring.neo4j.<name>.driver = <bean 名>`
选择自己的 Driver；留空则取 `spring.neo4j.default-driver`；它也留空则取容器中唯一的 `Driver` bean，仅当只有内置 `DefaultDriver` 时成立。
应用自己注册了 `Driver` 之后，留空即启动报错（两个候选）：给 bean 命名，写一次
`spring.neo4j.default-driver`，或只在要经它构建的实例上写 `driver`。模块注册自己的实现，配置决定用哪一个。

TLS 材料坏（CA/证书文件不可读）会让启动失败。服务器不可达只在 `ping=true` 时让启动失败；
默认 `ping=false` 时客户端照常构建，连通性问题在首次使用时暴露。

销毁方法叫 `Close`，和其它 client starter 用的是同一个词：`Client` 不内嵌
`neo4j.DriverWithContext`（它是私有的 `raw` 字段），所以 wrapper 自己的 `Close() error`
不会和驱动的 `Close(ctx)` 撞名；`Close` 释放 executor 并关闭裸驱动（client.go）。

### 2.2 治理覆盖什么——以及怎么覆盖

neo4j-go-driver 走二进制 Bolt 协议、无官方 OpenTelemetry 插桩、没有可拦截命令的
transport/dialer/hook——且 `ExecuteQuery` 是包级泛型函数，不是 driver 的方法。所以唯一的缝
在每个方法前面：wrapper 类型就是受治理面，`run.go` 是它们共用的那一个函数（与
starter-mongodb 同形状）。

| 类型 / 入口 | 受治理调用（op） | 纯转发 |
|--------------|--------------------|----------------|
| `Client` | `VerifyConnectivity`（`verifyConnectivity`） | `NewSession`（不发请求；交出 wrapper 自己的 `Session`）、`ExecuteQueryBookmarkManager`、`Target`、`Raw()` |
| `StarterNeo4j.ExecuteQuery[T]` | 整次查询作为 ONE 调用（`executeQuery`）——驱动的 `neo4j.ExecuteQuery` 是泛型函数，这个入口也只能是 | — |
| `Session` | `Run`（`run`）、`ExecuteRead`（`executeRead`）、`ExecuteWrite`（`executeWrite`）、`BeginTransaction`（`begin`） | `LastBookmarks`、`Close`、`Raw()` |
| `Transaction`（`ExecuteRead`/`ExecuteWrite` 回调内） | `Run`（`run`） | `Raw()`——managed transaction 的提交/回滚归驱动 |
| `ExplicitTransaction` | `Run`（`run`）、`Commit`（`commit`） | `Rollback`、`Close`、`Raw()` |
| `Result` | `Next`、`NextRecord`、`Peek`、`PeekRecord`、`Collect`、`Single`、`Consume`、`Records`（每次一个 `pull`，带语句的 Cypher） | `Keys`、`Err`、`Record`、`IsOpen`、`Raw()` |

一律不内嵌。裸驱动、裸 session、裸事务、裸 result 只能经各 `Raw()` 拿到，经它们发出的调用
既不受治理也不被观测——包括 `neo4j.ExecuteQuery(ctx, c.Raw(), ...)`，那会开一个裸 session。

**重试归属**是唯一值得记住的规则（`OpKind`，run.go）：

- **auto-commit** 语句（`Session.Run`）和 `VerifyConnectivity` 只有在实例设
  `retry-writes=true` 时才按配置的重试策略——治理层可以整次重跑；默认不重试。
- **事务内**的调用，治理层绝不重跑（`resilience.NoRetry`）：managed transaction
  （`ExecuteRead`/`ExecuteWrite`/`ExecuteQuery`），以及 explicit transaction 的每条消息
  （`begin`、`run`、`commit`——再发一次 COMMIT 等于对已结束的事务发消息）。超时、熔断、
  限流对它们照常生效。驱动自身的事务重试已钉为 0（`MaxTransactionRetryTime`），事务内的
  瞬时错误第一次就会抛给调用方。
- **结果取数**（`pull`）同样绝不重跑，不分语句种类：驱动的 result 会保留首个错误，重试轮
  只会再读到同一个错。
- 结果分类（所有调用共用）：`ClientError` 是服务端对请求的明确裁决——原样返回，既不计入
  熔断也不触发重试；`TransientError` 在策略适用的地方可重试。

| 同样自动 | 是什么 |
|--------|--------|
| 健康指示器 `neo4j:<name>` | 每次 actuator 探测跑 `HealthCheck`（**裸**驱动上的 `VerifyConnectivity`，让 readiness 反映后端而非限流器），除非实例置 `health=false` |
| 由 runtime 的执行器（`observe.WrapClientExecutor`）应用的 observe 层 | 唯一发射点：读声明的操作，发射 span + `db.client.*` 指标 + 访问日志 |

starter 只声明操作（[run.go]），信号由 resilience 层发射——`NewClient` 从治理运行时
构建 client 的 executor（`Runtime.ExecutorFor`，内部用 `observe.WrapClientExecutor`），
因此发射器是链条上唯一看得见整次调用（含重试）的点。信号在 starter-otel 安装的 OTel
globals 上为空操作，访问日志则恒按 log 包原生级别输出。

每次受治理调用的实际产出：

- span：名称 = `op`（如 `"run"`、`"pull"`、`"executeQuery"`），属性 `db.system=neo4j`、
  `db.operation=<op>`、有语句的调用带 `db.statement=<Cypher，截断至 512 字节>`（事务回调、
  `begin`、`commit` 没有）；span 由 resilience 发射器开启（kind 为 internal），因而覆盖每一次 attempt
- 指标：call 级 `db.client.operation.duration` 直方图、attempt 级
  `db.client.attempt.duration` 直方图，以及 `db.client.active_requests`（在飞 gauge），
  均带 db.system/operation 标签
- 访问日志：日志 tag `_app_neo4j_access` 下每次调用一条（`log.RegisterAppTag`），
  按原生级别——失败 → Warn；带 Cypher 文本的成功 → Debug（只采集语句文本，从不记录参数）；
  普通成功 → Info

### 2.3 一次查询的真实走读：`ExecuteQuery(... "MATCH ...")`

1. `ExecuteQuery` 构造操作的语义身份（`operation("executeQuery", query)`，[run.go]）并把它
   **显式**传给 executor——此处不碰 span、gauge 或日志。
2. 随即把调用交给 client 的链（`GuardCall.Run` → `chain.Run(ctx, exec, op, fn,
   neo4jOptions...)`）[run.go]。executor 在构造期已固定，调用因此走它——限流/熔断/超时，
   作用于服务标签 `neo4j:<service-name|uri>` [client.go]；且因 `runtime.ExecutorFor` 用
   `observe.WrapClientExecutor` 包裹了它，发射器会报告传给它的操作。这次调用的重试被收窄
   （事务调用，§2.2）。
3. 发射器开启 call span，随后 `neo4j.ExecuteQuery[T]` 在裸驱动上执行 Cypher（驱动自身的
   事务重试已钉为 0；它本来的语义见
   [驱动手册](https://neo4j.com/docs/go-manual/current/)）。
4. 发射器记录 call 级与 attempt 级时长直方图、平衡 gauge、结束 span、按结果发访问日志记录。

同样的走读适用于 `Session.Run`（op `run`，按策略重试）和 `Result` 的每次取数（op `pull`）。
只有经 `Raw()` 发出的调用绕过声明与发射。

### 2.4 服务发现寻址 —— 种子 + 路由模式下的自愈

设置 `service-name` 且 mesh 关闭时，driver 经 `runtime.DiscoveryResolver(ctx, "neo4j",
c.Discovery, c.ServiceName, c.Scheme)` 解析该条目 `discovery` label 所指的后端，在其上建
Resolver，`resolveSeed` 选一个合格端点
（非 disabled；优先 healthy 且非 drain）作为**路由种子**，把地址拼进 URI host [driver.go]。
这不是负载均衡：driver 在该种子上建池，之后所有服务器选择都由它自己的 routing table 完成。
真正继续跟随命名服务的是 driver 自己的 `AddressResolver` 钩子，由同一个 resolver 驱动
[driver.go]：路由驱动在"上次已知 routers + 种子 router"都失败后咨询它——也就是种子主机消失的
那一刻。所以路由模式的 client 能**不重启**恢复到当前集群。注册中心抖动时该钩子回吐 driver
手中已有的地址，绝不把一次读失败变成空路由表。mesh 模式（`GS_MESH_MODE=on`）下 sidecar 负责
发现+LB，URI 原样使用 [starter.go]。

`service-name` 要求 routing scheme（`neo4j`、`neo4j+s`、`neo4j+ssc`）；与直连 scheme
（`bolt`、`bolt+s`、`bolt+ssc`）组合会在绑定期被 `Config.Validate` 拒绝——直连驱动只在一个
地址上建池、之后再也不会咨询发现，种子会被永久固化。直连地址（VIP/sidecar/单机）仍然合法，
只是地址写在 URI 里、不设 `service-name`。

⚠ **刻意不接受管的端点选择。** 没有"每次查询挑选"可管：种子只被固化进 URI 字符串一次，
之后由 driver 的 routing table 选节点。因此 `spring.governance.client.loadbalance.services[N].balancer`
/ `request-failures` 对 neo4j 无效；它的治理止于保护策略（label 为
`neo4j:<service-name|uri>` 的 timeout / retries / breaker）。写在这里是为了让这个缺口读起来是
**决策**而不是遗漏。另外注意：driver 只在集群内（或单机 4.0+，其 routing table 只指向自己）
做均衡；同一名字下互相独立的实例**不会**被均衡——应前置 VIP/L4 或组成集群。

---

## 3. 逐 key 行为参考

全部 key 位于 `spring.neo4j.<name>.`——每个条目都是实例，经 `conf.BindEach` 直接
绑定（前缀即实现名，没有 `backend` 判别字段），不是 starter Pool 的绝对属性规则。

### 3.1 寻址与发现

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|---------|-------------------------|------------------------------|
| `driver` | string | — | 指定装配 client 的 `Driver` bean 名。留空继承 `spring.neo4j.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 | 指定不存在的 bean → 启动报错。 |
| `spring.neo4j.default-driver` | string | `""` | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错。 |
| `uri` | string | — | **必填**（`expr:"$ != ''"`）。scheme 决定路由+加密：`bolt`/`neo4j` 明文，`neo4j+s`/`bolt+s` 为带对端校验的 TLS，`+ssc` 为不校验的 TLS。⚠ 设置 `service-name` 时 host 被发现种子替换（examples/discovery/ 故意用哑地址 `neo4j://0.0.0.0:0`）。`service-name` 要求 routing scheme（`neo4j*`）。 URI 语法在绑定期校验，直连时也校验。 | 缺失 → 绑定报错并点名实例；scheme 非法 → 构造期 driver 报错；`bolt*` + `service-name` → 绑定期 Validate 报错。 |
| `service-name` | string | — | 经发现后端解析**路由种子**，并把同一 resolver 保留为 driver `AddressResolver` 的兜底（§2.4）。⚠ 需 routing scheme 且需匹配的命名后端 bean。 | 后端未注册 → 启动报错 "neo4j: resolve service …"；直连 scheme → Validate 报错。 |
| `scheme` | string | — | 把发现收窄到单一传输 scheme 的端点；仅 `service-name` 生效时被读取。 | — |
| `discovery` | string | — | 用哪个已注册后端解析 `service-name`。由条目自己声明，没有家族级兜底。 | service-name 已设但未配置或名字无对应 bean → 启动报错。 |

### 3.2 认证与连接池

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|---------|-------------------------|------------------------------|
| `username` | string | — | 与 `password`/`realm` 组成 BasicAuth。⚠ `username` 为空 ⇒ NoAuth 匿名连接。 | 在启用认证的服务器上留空 → 首次查询报错（`ping=true` 时为启动期 fail-fast 报错）。 |
| `password` | string | — | 见上。 | 错误 → 首次查询报错（`ping=true` 时为 fail-fast 报错）。 |
| `realm` | string | — | 传给 BasicAuth 的 realm。 | — |
| `max-connection-pool-size` | int | 100 | 每 host 最大连接数（驱动语义）。 | 过小 → 突发下报取连接错误（驱动固定 1m 的获取超时）。 |
| `max-connection-lifetime` | duration | 1h | 连接退役重连窗口。 | — |
| `ping` | bool | `false` | 启动连通探活：true 时构造期跑一次 `HealthCheck`（`VerifyConnectivity`），不可达则启动失败，恢复 fail-fast。默认关闭，使尚未就绪的 server 不阻塞启动。 | `ping=true` 且 server 已挂 → 启动报 "failed to verify neo4j connectivity …"。 |
| `ping-timeout` | duration | `1500ms` | `ping` 启动探测的预算：一次拨号 + TLS 握手 + 鉴权 + 一个最简请求。只在握手确实慢时调大；服务端没起来应该关 `ping`，而不是拉长等待。 | 太小 → 握手慢的后端启动失败；太大 → 后端宕机时启动缓慢。 |
| `retry-writes` | bool | `false` | 解除 auto-commit 语句（`Session.Run` 与 `VerifyConnectivity`）的不重试保护；事务内语句与结果取数始终不重试。 | 默认时治理 `retry.*` 不会重跑 auto-commit；设为 true 后重复执行由配置者负责。 |
| `health` | bool | `true` | 本实例是否贡献 `health.Indicator`（名 `neo4j:<name>`）供 actuator 就绪/启动探测。置 false 可把该实例排除在聚合健康报告之外。 | `health=false` → `/readyz` 无 `neo4j:<name>` 组件。 |

三个驱动参数在代码里固定、不可配置：`ConnectionAcquisitionTimeout = 1m`、
`SocketConnectTimeout = 5s`、`MaxTransactionRetryTime = 0`（治理重试是唯一的重试；
[driver.go]）。

### 3.3 TLS

URI scheme 决定加密与对端校验：`bolt`/`neo4j` 明文，`bolt+s`/`neo4j+s` 加密并校验拨号
主机，`bolt+ssc`/`neo4j+ssc` 加密但不校验（`+ssc` 是唯一跳过校验的方式）。`tls` 块只提供
CA bundle 与客户端证书。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|---------|-------------------------|------------------------------|
| `tls.ca-file` | string | — | PEM CA bundle 装入 `RootCAs`。仅对 `+s`/`+ssc` scheme 生效；明文 `bolt`/`neo4j` 下被忽略（[applyTLS]）。 | 配了明文 `bolt://`/`neo4j://` → 被忽略。不可读/非法 → 启动报错 "neo4j: read ca cert" / "neo4j: no certificates parsed from ..."。 |
| `tls.cert-file` / `tls.key-file` | string | — | 双向 TLS 客户端证书（static provider）。⚠ 两者成对。 | 不可读/非法 → 启动报错 "neo4j: load client certificate"。 |
| `tls.enabled` | bool | false | 形状对齐的占位符；它不控制加密——加密由 URI scheme 决定（`+s`/`+ssc`）。 | — |
| `tls.server-name` | string | — | 绑定期拒绝（`Config.Validate`）：驱动每次连接都按拨号主机重写 `ServerName`，对端名校验始终使用实际拨号的主机。 | 配了 → 绑定期 Validate 报错并点名 `tls.server-name`。 |
| `tls.insecure-skip-verify` | bool | false | 绑定期拒绝（`Config.Validate`）：驱动按 URI scheme 重写 `InsecureSkipVerify`；`+ssc` 是唯一跳过校验的方式。 | 设为 true → 绑定期 Validate 报错并点名 `tls.insecure-skip-verify`。 |

### 3.4 插桩

本模块**没有插桩配置 key**（没有 level、没有跳过名单、没有参数上限）：wrapper 上每个
受治理调用的声明无条件开启（[run.go]），信号由 resilience 层发射；trace/指标搭乘 starter-otel
安装的 OTel globals（`spring.observability.*`）。

核对：starter Config 里 14 个 `value:"..."` tag（含 `tls` 块；它的 6 个子键来自
`cloud/security.TLSConfig`）对应上表 key；`spring.neo4j.default-driver` 是并列的族级键，
内嵌 timeout/retry 基线另带 `timeout`、`connect-timeout` 与 `retry.*`（`schema.json` 顶层
共 17 个属性）。

---

## 4. 验证与故障演练

### 4.1 经 actuator 看健康

```bash
curl -s :9370/readyz | jq .      # components 含 "neo4j:graph"、"neo4j:analytics"
docker stop starter-neo4j        # 指示器跑 HealthCheck → 组件翻 DOWN
curl -s :9370/readyz             # 503 OUT_OF_SERVICE
docker start starter-neo4j       # 下次探测翻回 UP——无需重启
```


### 4.2 可观测性 —— 声明的操作产出什么

```bash
grep _app_neo4j_access app.log | tail -1
# db.system=neo4j db.operation=run status success duration_ms=...（每次受治理
# 调用一条；带 Cypher 的成功为 Debug，普通成功为 Info，失败为 Warn）——由 resilience 层发射
curl -s :9370/metrics | grep -E 'db.client.(operation|attempt).duration|db.client.active_requests'
# call 级 + attempt 级时长直方图 + 在飞 gauge，db.system=neo4j
# span：examples/observability/ 用 trace.exporter=stdout，其 check.sh 断言导出的 span
# 带 db.system=neo4j
```

反向演练：`neo4j.ExecuteQuery(ctx, c.Raw(), ...)`——无 span、无指标、无访问日志。这份
静默是 `Raw()` 路径，不是管线坏了（§2.2）。

### 4.3 韧性演练（examples/governance/）

治理规则放在示例自己的文件里，由
[examples/governance/source.go](examples/governance/source.go) 中的 `source.FileSource` bean 接线：
[conf/timeoutretry.properties](examples/governance/conf/timeoutretry.properties)、
[conf/breaker.properties](examples/governance/conf/breaker.properties)、
[conf/ratelimit.properties](examples/governance/conf/ratelimit.properties)。这些规则的 service
标签是 `neo4j:bolt://127.0.0.1:7687`。

运行 governance 示例（`cd examples/governance && go run .` 或 `./check.sh`）：它在应用运行期间
改写各规则文件，并自断言无需重启即可生效——极小的超时使慢查询以 `chain.ErrCallTimeout` 或
驱动自身的 context 截止错误失败，打开后的熔断器使下一次调用以 `chain.ErrCircuitOpen` 被拒绝，
收紧的限流规则使突发调用的一部分以 `chain.ErrRateLimited` 被拒绝。规则文件变化由
`FileSource` 拾取，executor 在新策略下重建。

`-concurrency` 与 `-duration` 是压测二进制
[examples/load/](examples/load/) 的 flag（`go run . -concurrency=16 -duration=5s`）；
governance 示例没有定义 flag。

该示例没有接线故障注入：其 `source.go` 只注册了 timeoutretry、breaker、ratelimit 三个
FileSource。故障规则（`spring.fault.client.rules[]`）来自单独的 fault 文档，由各自的
`Source[fault.Document]` bean 提供（见 cloud/governance/capability/fault 的 README）。

### 4.4 发现演练

注册后端 bean（见 examples/discovery/discovery.go——它注册 `default` 后端），并设
`discovery=default`、`spring.neo4j.graph.service-name=neo4j-cluster` 与哑
`uri=neo4j://0.0.0.0:0`。启动 info 日志是 `create neo4j client success`，带
`uri=neo4j://0.0.0.0:0`（脱敏后的配置 URI）与 `service_name=neo4j-cluster`；拼接后的种子
不会被打印。discovery 示例通过一次经后端解析地址执行的查询证明种子被使用。示例用的静态
后端永远返回同一地址，杀掉实例后无处可恢复；换成会重新发布集群的真实后端时，种子 router
失败后路由驱动会调用 `AddressResolver` 重读路由表，**无需重启**继续工作（§2.4）。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|---------|--------------|-----|
| 启动报 "failed to verify neo4j connectivity" | 服务器不可达 / 凭证错误 / TLS 不匹配 | fail-fast 探测仅在 `ping=true` 时执行（默认关闭）[newClient]；修连通性或认证，或去掉 `ping` 把失败推迟到首次查询。 |
| 启动报 "neo4j: resolve service X" | 设了 `service-name` 但 `discovery` 名下无后端 | 注册后端（examples/discovery/discovery.go）或去掉 service-name。 |
| 查询正常但无 span/指标/访问日志 | 代码经 `Raw()`（或自己建的驱动）到达驱动 | 走 wrapper：`StarterNeo4j.ExecuteQuery`，或 `Client.NewSession` 及其交出的句柄（§2.2）；真实导出需 import starter-otel。 |
| 治理已开却没有保护 | 同上：调用没经过 wrapper | 同上。另：managed transaction 治理层绝不重跑（§2.2）。 |
| TLS 配置似乎不起作用 | URI scheme 是明文 `bolt://`/`neo4j://`（`tls` 块在此被忽略） | 把 scheme 换成 `neo4j+s://`/`bolt+s://`（校验拨号主机）或 `+ssc://`（跳过校验）；信任库与客户端证书用 `tls.ca-file` / `tls.cert-file`+`key-file` [applyTLS]。配 `tls.server-name` / `tls.insecure-skip-verify` 会在绑定期直接失败（驱动每次连接都覆写这两个字段）。 |
| 发现端点已变，client 仍拨旧地址 | 示例的静态后端永远返回同一地址，`AddressResolver` 无处可恢复 | 改用会重新发布当前集群的后端；路由驱动在已知 router 与种子都失败后会调 `AddressResolver` 重读（§2.4）。只有后端持续返回旧地址时才需要重建 client。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 14 个 Config `value:` tag（13 个标量 key 加 `tls` 块，`tls` 有 6 个子键）加内嵌 timeout/retry 基线 |
| 其中必填 | 1（`uri`） |
| quickstart 前置外部依赖 | 1（Neo4j） |
| "注意/坑" 条数 | 6 |

设计说明（审计台账）：

- wrapper 上每个调用自动受治理；只有 `Raw()`（或应用自建的驱动）不受治理、不被观测。
  之前的台账把可选辅助函数称为"可达的最深接缝"，理由是 `neo4j.SessionWithContext` 含未导出
  方法、外部类型无法实现——这个论点不成立：wrapper 不实现该接口，而是持有一个、并交出
  自己的 `Session`/`Transaction`/`Result` 类型。wrapper 只依赖它实际调用的那几个接口切片
  （client.go、result.go 里具名），这也让 resilience_test.go 能用替身而无需真服务。
  `neo4j.ExecuteQuery` 保持为包级 `StarterNeo4j.ExecuteQuery[T]`，因为 Go 没有泛型方法。
- 事务内有意识地收窄重试（`OpKind`）：治理重试会把整段当作一个 NEW 事务再跑一遍；
  explicit transaction 的 COMMIT 不得重发。驱动自身的事务重试已钉为 0
  （`MaxTransactionRetryTime`），两层绝不相乘。结果取数同样绝不重跑（result 保留首个
  错误）。超时/熔断/限流不受影响。
- `tls.enabled` 是占位，`tls.server-name` / `tls.insecure-skip-verify` 在绑定期被拒绝
  （驱动每次连接都覆写这两个字段；加密与校验由 URI scheme 决定）；实际生效的是 `ca-file` 与 `cert-file`/`key-file`
  （[applyTLS]）。发现是种子解析加驱动的 `AddressResolver` 兜底（§2.4），没有逐次调用的
  负载均衡挑选。
- fail-fast 探测的上限是本 starter 自己的 `ping-timeout` 键（`config.go`）。
