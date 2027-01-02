# starter-tdengine 使用说明（参考手册）

详细使用文档。概述见 [README_CN.md](README_CN.md)。所有行为声明均与源码核对
（`starter.go`、`config.go`、`client.go`、`driver.go`、`tdengine_test.go`）
并锚定可运行的 [examples/basic/](examples/basic/)——文内以方括号给出 file:line 抽查点。**TDengine SQL 语义、
DSN 格式与 driver-go WebSocket 连接器属于 [TDengine 官方文档](https://docs.taosdata.com/reference/connector/go/)**
（WebSocket 端点由 [taosAdapter](https://docs.taosdata.com/reference/taosadapter/) 提供）——
本文只写 go-spring 的增量。

**激活条件**：出现任意 `spring.tdengine` key（模块为 `OnProperty("spring.tdengine")` 前缀匹配，
[starter.go:75]）。前缀即实现名，`conf.BindEach` 直接绑定每个 `spring.tdengine.<name>` 条目
——没有 `backend` 判别字段。每个条目创建一个名为 `<name>` 的 `*StarterTDengine.Client` bean，
并注册名为 `tdengine:<name>` 的健康指示器。

---

## 1. 完整工程示例

一个服务配两个 TDengine client 指向同一实例，外加探针、指标与 trace。文件树：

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
    github.com/taosdata/driver-go/v3 latest      // 由 starter 间接引入
    go-spring.org/spring           v1.3.x
    go-spring.org/starter-tdengine latest
    go-spring.org/starter-actuator latest        // 可选：readiness + /metrics
    go-spring.org/starter-otel     latest        // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-tdengine"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** —— 注入 wrapper，用超级表范式跑真实 SQL：

```go
package service

import (
    "context"

    "go-spring.org/spring/gs"
    "go-spring.org/starter-tdengine"
)

type Service struct {
    // 永远注入 wrapper 类型 *StarterTDengine.Client。它内嵌裸 *sql.DB，
    // ExecContext/QueryContext/QueryRowContext/PingContext 等整个 database/sql
    // 方法集都按原样提升 [client.go]。
    Admin *StarterTDengine.Client `autowire:"a"` // 不带默认库
    Power *StarterTDengine.Client `autowire:"b"` // DSN 固定 /power
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            for _, q := range []string{
                "CREATE DATABASE IF NOT EXISTS power",
                "CREATE STABLE IF NOT EXISTS power.meters (ts TIMESTAMP, current FLOAT) TAGS (location BINARY(24))",
                "INSERT INTO power.d001 USING power.meters TAGS('beijing') VALUES (NOW, 10.5)",
            } {
                if _, err := s.Admin.ExecContext(ctx, q); err != nil {
                    panic(q + ": " + err.Error())
                }
            }
            var n int
            // 走 "b" client，其 DSN 已选定 power 库。
            if err := s.Power.QueryRowContext(ctx, "SELECT COUNT(*) FROM meters").Scan(&n); err != nil {
                panic(err)
            }
        }
    })
}
```

**conf/app.properties** —— 上述用到的完整配置面（DSN 取自
[examples/basic/conf/app.properties](examples/basic/conf/app.properties)）：

```properties
# --- 两个 client，同一实例 -----------------------------------------------------
# DSN 为驱动统一格式；ws() = 经 taosAdapter:6041 的 WebSocket。
spring.tdengine.a.dsn=root:taosdata@ws(127.0.0.1:6041)/
spring.tdengine.a.pool.max-active=4
spring.tdengine.a.pool.max-idle=2

spring.tdengine.b.dsn=root:taosdata@ws(127.0.0.1:6041)/power

# --- 可观测恒开启：resilience 层在 starter-otel 的全局 provider 上发射 span ----
# 与 db.client.* 指标，访问日志走 log 包原生分级。starter 只声明每条语句的身份。

# --- actuator + otel ----------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
```

**验证**（先起 TDengine——[examples/basic/ 的 docker-compose.yml](examples/basic/docker-compose.yml)
自带 3.3.6.0，taosAdapter 在 6041）：

```bash
docker compose -p gs-tdengine-demo up -d          # 等约 30s；taosAdapter 启动偏慢
go run .                        # DSN 不可达则启动 fail fast（需 ping=true；默认关闭，§2.1）
curl -s :9370/readyz | jq .     # components 含 tdengine:a 与 tdengine:b
curl -s :9370/metrics | grep -E 'db_client_(operation|attempt)_duration'   # 逐语句直方图
grep _app_tdengine_access app.log | tail -3        # 每条语句一条记录
docker exec -it <container> taos -s "SELECT COUNT(*) FROM power.meters"   # 1
```

[examples/basic/](examples/basic/) 本身（单 client `a`，`check.sh` 自断言往返）是冒烟锚点；
上面的 otel/actuator 块是 client 家族的标准组合配置。

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-tdengine
  └─ gs.Module(OnProperty("spring.tdengine"))：出现任意 spring.tdengine key 触发
        └─ conf.BindEach(p, "${spring.tdengine}", ...) → 每个 <name> 条目一份 Config
              ├─ Provide(newClient, ContextArg(), ValueArg(name), ValueArg(c),
              │         TagArg(c.Driver)).Name(<name>).Destroy((*Client).Close)
              └─ health=true 时：Provide health.Indicator，命名 "tdengine:<name>"
                     （按名注入 *Client；Probe 调 HealthCheck）

gs.Run()
  ├─ 构造 newClient [starter.go:120]：注入的 Driver bean——必填、永不为 nil；内置
  │     DefaultDriver 无条件注册，条目按名选择自己的 Driver：
  │     `spring.tdengine.<name>.driver = <bean 名>`（留空继承
  │     spring.tdengine.default-driver；它也留空则取容器中唯一的 Driver bean，
  │     仅当只有内置 DefaultDriver 时成立；应用自己的 Driver 必须命名并显式指定，
  │     否则启动报歧义错；指定的 bean 不存在则启动失败）
  │     → d.CreateClient(ctx, name, c, runtime) [driver.go:88]：构造器把注入的
  │       *outbound.Runtime 交给 driver；DefaultDriver 经 taosws.ParseDSN 解析 DSN、
  │       按 tls 块改端点 scheme / skipVerify（applyTLS）、taosws.NewConnector 建
  │       taosWS connector，再调 NewClient
  │     → NewClient [client.go:106]：建共享 slot、包 guardedConnector、开 *sql.DB 池、
  │       把 pool 块翻译到池上（SetMaxOpenConns/SetMaxIdleConns/SetConnMaxLifetime）、
  │       把池的 stats 快照注册到 runtime.PoolObserver——身份 + 守卫一次装好，无 Init 钩子
  │     → NewClient 算出 service = label.ServiceLabel("tdengine", dsnAddr)
  │       （"tdengine:<dsn addr>"）与 exec = runtime.ExecutorFor("tdengine", service,
  │       nil, c.TimeoutRetry)，并装到 slot 上——client 返回时即已完整。resilience
  │       manager 必填——容器始终提供，不存在 unmanaged/仅观测的兜底
  │     → 仅 ping=true：fail-fast 探测 HealthCheck(ctx, cl)——在装配完成之后跑；
  │       starter 用墙钟按 ping-timeout 限定探活（后台 db.PingContext，到期即返回，
  │       不依赖 taosWS 遵守 context；底层调用仍跑到驱动 socket 超时）；
  │       失败则 Close 半成品 client，启动失败
  ├─ readiness：指示器对每实例跑 HealthCheck（starter 墙钟限定 ping）
  └─ SIGTERM → PreStop（pool observer）：注销池指标；Close：chain Release → db.Close
```

DSN 格式非法会在 DSN 解析阶段让启动失败。凭据不对、server 不可达或 server 低于驱动下限
只在 `ping=true` 时让启动失败；默认 `ping=false` 时它们在首次使用时暴露（版本下限：
driver-go v3.8.2 在 WebSocket 路径要求 server ≥ 3.3.6.0；见 README 的设计说明）。

**装配扩展点**：client 装配由 `Driver`（接口，见 `driver.go`）负责。内置 `DefaultDriver`
**无条件**注册（`gs.Provide(func() Driver {...})`）；没有任何东西覆盖或取代它。公司/伞包
starter 把自己的 `Driver` 作为**具名** bean 提供（`gs.Provide(func() StarterTDengine.Driver{...}).Name("corp")`，
因为是 bean，可在装配期注入从配置文件绑定的配置），与内置那个并存。`spring.tdengine` 下每个
条目都经其 `${driver}` 键指向的 bean 构建；留空则取 `spring.tdengine.default-driver`；它也留空则取容器中唯一的 `Driver` bean，仅当只有内置
`DefaultDriver` 时成立——应用自己注册了之后留空即启动报错，因此要给 bean 命名，写一次
`spring.tdengine.default-driver`，或只在要经它构建的实例上写 `driver`。构造器要求必须有 Driver——装配内没有 nil 兜底。
模块注册实现，配置决定用哪一个。

### 2.2 语句 seam —— 精确顺序与理由

`database/sql` 没有拦截器链，因此 guard 落在 `driver.Conn` 层：DefaultDriver 把
taosWS connector 交给 `NewClient`，由它包进 `guardedConnector`，池内每条连接都是
`guardedConn` [driver.go:195-348]。这是 gorm callback 链与 HTTP RoundTripper 适配器在
database/sql 里的对应物——意味着治理是**逐语句且透明的**：调用点无需 opt-in，架在池上的
ORM 同样被覆盖 [见 README 的设计说明]。

一条语句，例如 `QueryContext("SELECT COUNT(*) ...")`：

```
*sql.DB 池
  └─ guardedConn.QueryContext [driver.go:253]
        ├─ 构造操作：operation(ctx, prop, "query", sql)——语句的语义身份
        │    （db.system/db.operation、SQL 作 detail、访问日志 tag）
        ├─ 经 client 的链运行：slot.chain.Run(ctx, op, call)；默认链是
        │    GuardCall → RawCall [client.go:109, driver.go:176]
        │    ├─ GuardCall 在 op 上写明 service，并执行 chain.Run(ctx, exec, op, fn)
        │    │    （外层：限流/熔断/故障注入在语句执行**之前**裁决；被拒绝的语句
        │    │     根本到不了连接——有单测 [tdengine_test.go:148-176]。
        │    │     resilience manager 必填、容器始终提供，声明总能到达发射器。）
        │    │    └─ resilience executor **发射**（starter 自身不发射任何东西）：一个
        │    │         call span（"query"）、call 级 db.client.operation.duration、
        │    │         每次下游尝试一条 db.client.attempt.duration、
        │    │         resilience.client.calls 计数，以及一条访问日志——重试一并包含。
        │    └─ RawCall 以本轮 context 执行调用
        └─ taosWS conn → websocket → taosAdapter
```

操作在知道语句文本的地方构造，并作为 `chain.Operation` 参数显式传给 `chain.Run`，
executor 在 Execute 入口读取它。driver-go 自身不带埋点，所以本 starter 只声明语句身份
（见 driver.go），由 resilience 层作为三信号（span + 指标 + 日志）的唯一发射点。

预处理语句路径同样受守卫：`PrepareContext` 本身是独立一轮（声明为 `prepare`——驱动会
初始化服务端语句句柄并把 SQL 发过去），它返回的语句是 `guardedStmt`，其每次 `Exec`/`Query`
都经 chain 执行，以预处理时的 SQL 为身份。一个限制：taosWS 的 `Stmt` 只实现了无 ctx 的
`Exec`/`Query` 一对（没有 `driver.StmtExecContext`/`driver.StmtQueryContext`），
`database/sql` 因此回退到它们，调用方的 context 到不了驱动；该轮的超时到不了网络层——
由驱动自己的 `readTimeout` 兜底。限流、熔断、故障注入层和所有信号仍然生效。

**归咎规则**：带服务端错误码的错误（`*taoserrors.TaosError`，码既不是驱动的 UNKNOWN 也不是
invalid-connection）在轮结算前被标记为 `chain.AnswerError`——服务端已答复该语句，所以不是
端点故障证据（不计失败连击、不进熔断证据），与 redis 家族处理服务端答复错误的规则一致。
不声明重试类（驱动不发布错误码表）。

**不在 guard 覆盖内**的路径：

- 拨号（`guardedConnector.Connect`）：它发生在每条语句的轮之外。它会被计数
  （dialed / dialFailed）供池指标使用。
- `Begin` 透传：TDengine 无事务，底层 driver 会报错。
- 健康探测（`PingContext`）不经过声明/executor。
- `QueryContext` 返回后的结果集读取：`rows.Next()` 在轮之外执行。

**taosWS 在所有调用上都忽略请求 context。** `Connect`、`Ping`、`PrepareContext`、
`ExecContext`、`QueryContext` 都只从 context 里取请求 ID（或直接丢弃），从不等待其截止
时间。治理 `timeout` 规则或 `connect-timeout` 因此无法中断在途交换：调用会在驱动自己的
DSN `readTimeout` / `writeTimeout`（默认 5m / 10s）或 websocket 拨号器 45s 握手超时到期时
返回。resilience 层随后对结果分类——治理截止时间已过时，指标与访问日志里出现
`call_timeout`，而调用方拿到的是驱动的错误。`ping-timeout` 则不同：starter 自己用墙钟限定
`HealthCheck`（启动探活与健康检查都走它），到期即返回；taosWS 的 `Ping` 仍不感知 context，
超时后底层调用会继续跑到驱动自身的 socket 超时。

执行器为直通实现时语句原样透传——零配置直通，在槽位层有单测覆盖
[tdengine_test.go:137-146]。经构造器出来的槽位一定有真实执行器（由 [NewClient] 装入），
且 resilience manager 必填、容器始终提供，所以实际中语句总被观测并受治理。

### 2.3 service label

`serviceLabel` 取 DSN **首个端点**的展示安全地址
（"root:taosdata@ws(127.0.0.1:6041)/power" → "127.0.0.1:6041"）并拼出
`tdengine:<addr>` [starter.go `dsnAddr`、client.go]。地址经驱动自己的解析与归一化
读取（taosws.ParseDSN + Normalize）——DSN 只有一个读者，starter 自己不维护语法。
限流/熔断状态按 TDengine 实例划分，而非按语句或按库：指向同一 host:port 的两个
client（上面的 `a` 与 `b`）即使 DSN 不同也共享一个桶；多端点 DSN（`ws(a,b)`）是
一个 client、因此一个桶，以首个端点命名。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.tdengine.<name>.` 下——前缀即实现名，每个条目都是一个实例，经
`conf.BindEach` 按实例绑定（不是 starter-Pool 的绝对属性规则）。完整清单，已与
`grep -rhoE 'value:"[^"]+"'` 双向核对：

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `driver` | string | 空 | 指定装配 client 的 `Driver` bean 名。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 | 拼错 → 启动失败。 |
| `spring.tdengine.default-driver` | string | 空 | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错。 |
| `dsn` | string | — | **必填**（expr `$ != ''` [config.go:44]）。驱动统一 DSN `[user[:password]@]ws(host:port)/[dbname][?params]`。也是 resilience service label（§2.3）与启动错误信息的来源。taosWS 忽略请求 context（§2.2），所以真正限定交换的是 DSN 参数 `readTimeout` / `writeTimeout`（默认 5m / 10s）。TLS 也可由 `tls` 块开启（见下）；不配 `tls` 时沿用 DSN 的 `wss(...)` scheme 与 `skipVerify=true`。 | 空 → 绑定启动报错。地址/凭据错 → 首次使用时（`ping=true` 时为 fail-fast ping）报 "failed to reach tdengine at <addr>"。 |
| `tls.*` | block | `tls.enabled=false` | 共享 `security.TLSConfig` 块，但 taosWS 驱动只能表达其中两项：`tls.enabled=true` 把所有端点强制为 `wss`（不重写 DSN 即开启加密）；`tls.insecure-skip-verify=true` 映射驱动的 `skipVerify`。驱动（`ws/unified/config.go`）只有 `Net`（ws/wss）与 `SkipVerify`，没有证书或拨号器钩子，所以 `tls.ca-file`、`tls.cert-file`、`tls.key-file`、`tls.server-name` 无法生效，`Config.Validate` 在绑定期直接拒绝。`tls.enabled=false` 时由 DSN scheme 决定是否加密。 | 设置 CA/证书/server-name → 绑定报 "not supported: the taosWS driver exposes only wss and skipVerify (no certificate hook)"。 |
| `pool.max-active` | int | 10 | 内嵌池的 `db.SetMaxOpenConns`（0 = 不限）。即共享的 `connpool.Settings` 块，翻译到 database/sql 上。 | 过小 → 语句排队等连接。 |
| `pool.max-idle` | int | 5 | `db.SetMaxIdleConns`。⚠ 应 ≤ max-active（database/sql 会静默封顶，但超出即是配置坏味道）。 | 大于 open conns → 被钳制，idle 抖动。 |
| `pool.max-lifetime` | duration | 2m | `db.SetConnMaxLifetime`：连接的总寿命。家族默认值；这里没有 discovery 需要跟随，调大也安全。 | — |
| `ping` | bool | `false` | 启动连通探活：true 时构造期 ping 一次（`HealthCheck`），不可达则启动失败，恢复 fail-fast。默认关闭，使尚未就绪的 server 不阻塞启动。 | `ping=true` 且 server 已挂 → 启动报 "failed to reach tdengine at <addr>"。 |
| `ping-timeout` | duration | `1500ms` | starter 自己实现探活（`HealthCheck`，启动 ping 与健康指示器共用）的墙钟上限：`database/sql` 的 Ping 放到后台执行，到期即返回超时错误，不依赖 taosWS 是否遵守 context。超时后底层驱动调用仍会继续到自身 socket 超时（45s 握手或 DSN `readTimeout` / `writeTimeout`）。 | 到期返回 `tdengine: ping timed out after <值>`；调大需权衡启动/就绪探测的等待时间。 |
| `health` | bool | `true` | 本实例是否贡献 `health.Indicator`（名 `tdengine:<name>`）供 actuator 就绪/启动探测。置 false 可把该实例排除在聚合健康报告之外。 | `health=false` → `/readyz` 无 `tdengine:<name>` 组件。 |

client 装配由 `Driver` bean（见 §2.1）负责：无条件注册的内置 `DefaultDriver`，或应用自己
提供的 bean——每个条目用 `driver` 按名选择。没有观测类 key——插桩与池指标恒开启（§4.2）。池指标沿用家族的
`connpool.*` 词汇，`pool` 属性取 service label；`database/sql` 没有 reuse 计数器，所以本
starter 不会上报 `connpool.acquire.total` 的 `hit` 结果（reuse 看 idle/active 水位），
`dialed` 与 `failed` 在 connector 处计数。

---

## 4. 验证与故障演练

### 4.1 经 actuator 的健康检查

```bash
curl -s :9370/readyz | jq .      # components：tdengine:a、tdengine:b（探针 = PingContext）
docker stop <tdengine>           # 指示器 ping 失败 → component 翻 DOWN
curl -s :9370/readyz             # 503 OUT_OF_SERVICE
docker start <tdengine>
```

探针会真实拉起一条 websocket 连接并走一遍 taosAdapter 的 action 链
[`HealthCheck`] in `starter.go`。

### 4.2 starter 声明什么，resilience 层发射什么

starter 逐调用不发射任何东西：它把每条语句的身份声明为一个 `chain.Operation`
（`driver.go`）——语句种类（`exec`/`query`/`prepare`）、`db.system`/`db.operation`
标签，以及作为 `db.statement` detail 的 SQL（截断至 512 字节）——并显式传给
`chain.Run`。resilience 层是 executor 链条上唯一看得见整次调用的点，它据此发射全部信号。

| 信号 | 名称 / 形态 | 属性 |
|--------|--------------|------------|
| Span | `exec` / `query` / `prepare`（操作名，由 resilience 层开启） | `db.system=tdengine`、`db.operation=exec\|query\|prepare`、`db.statement=<sql，截断至 512 字节>` |
| 指标 | `db.client.operation.duration`（直方图，s）——每次调用，含重试 | `db.system`、`db.operation`、`status` |
| 指标 | `db.client.attempt.duration`（直方图，s）——每次下游尝试 | `db.system`、`db.operation`、`status` |
| 指标 | `db.client.active_requests`（up-down counter） | `db.system`、`db.operation` |
| 指标 | `resilience.client.calls`（counter） | `system=tdengine`、`service`、`status=ok\|error`，另有完备的 `resilience.error_type`（门禁词或 `call_timeout`、`connect_failed`、`resource_exhausted`、`context_canceled` 或 `unknown`） |
| 日志 | tag `_app_tdengine_access` | db.system=tdengine db.operation=… status duration_ms；错误 → Warn，成功且带 SQL → Debug，普通成功 → Info |

未引入 starter-otel 时，span/指标是 no-op（全局 provider 为空）——只有访问日志产出，
且不带 trace_id。

```bash
curl -s :9370/metrics | grep -E 'db_client_(operation|attempt)_duration|db_client_active'
grep _app_tdengine_access app.log | tail -1
# db.system=tdengine db.operation=exec status=ok duration_ms=... "INSERT INTO power.d001 ..."
```

### 4.3 resilience 演练

配好治理规则源后，为 service `tdengine:127.0.0.1:6041`（§2.3）配策略——
例如限流。压测 `ExecContext`；超限语句以 `chain.ErrRateLimited` 拒绝，
**不会到达连接**（有单测 [tdengine_test.go:148-176]），体现在
`resilience.client.calls{resilience.error_type="rate_limited"}` 与 `_app_tdengine_access` tag 下的一条
Warn 日志。运行期切换策略——规则文档变化后 executor 热加载，无需重启。governance 示例
[examples/governance/](examples/governance/) 经本地慢代理与 `conf/*.properties`
FileSource 演练超时/重试、熔断与限流规则；它的 DSN 设置了 `readTimeout=300ms`，因为
taosWS 忽略治理超时的 context（§2.2）。

### 4.4 fail-fast 演练

```bash
docker stop <tdengine> && go run .    # 退出并报 "failed to reach tdengine at 127.0.0.1:6041"
```

启动 ping 仅在 `ping=true` 时执行。它调用 starter 自己的 `HealthCheck`，由 `ping-timeout`
（默认 `1500ms`，[config.go:66]、[starter.go:141-147]）在 starter 侧墙钟截断：到期即返回超时，
不再等 taosWS（其 `Ping` 忽略 context；超时后底层调用仍会跑到自身 socket 超时）。启动成功即
证明凭据、DSN 与 server 版本全部正常；默认 `ping=false` 时失败推到首次使用才暴露。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动失败 "failed to reach tdengine at ..." | 地址不可达 / 凭据错 / taosAdapter 未就绪 | 修 DSN；等 6041 端口（镜像要起多个服务——check.sh 等 90s + 5s）。 |
| 启动失败，driver 版本报错 | WebSocket 路径 server < 3.3.6.0（driver-go v3.8.2 下限） | 升级 server 镜像。 |
| 绑定在 `dsn` 上启动失败 | `spring.tdengine.<name>.dsn` 缺失或为空 | expr tag 强制非空——补上。 |
| SQL 正常但健康检查 DOWN | 池被占满（pool.max-active 过低），探针拉不到新连接 | 调大 pool.max-active；看 /readiness 里 component 的错误详情。 |
| 无 span/指标 | 未引入 starter-otel | resilience 层在 OTel 全局 provider 上发射；import starter-otel。 |
| 无访问日志 | logger 级别过滤掉 Debug/Info，或日志 tag 被过滤 | 检查 logger 级别及对 `_app_tdengine_access` 的配置。 |
| 治理 timeout 或 `connect-timeout` 无法中断慢调用 | taosWS 在所有调用上忽略请求 context（`Connect`、`Ping`、`ExecContext`、`QueryContext`、`PrepareContext`） | 设置 DSN 的 `readTimeout` / `writeTimeout`；拨号由驱动 45s 握手超时兜底。（`ping-timeout` 已由 starter 墙钟强制，不受此限。） |
| 预处理语句的超时在网络上不生效 | taosWS 的 `Stmt` 只实现无 ctx 的 `Exec`/`Query` 一对；调用方的 context 到不了驱动 | 用驱动的 `readTimeout` DSN 参数兜底；熔断器仍能看到失败。 |
| 服务端错误（"表不存在"）不触发熔断 | 设计如此：带服务端码的答复是 answer，不是端点证据 | 修语句；真正的宕机（传输失败）仍会触发。 |
| 缺少 `connpool.acquire.total{outcome="hit"}` | `database/sql` 不暴露 reuse 计数 | reuse 看 idle/active 水位。 |
| 熔断状态跨"库"共享 | service label 按 host:port 划分，DSN 参数不参与 | 有意为之（按实例划分）；要分桶就分开 host。 |
| `Begin` 报错 | TDengine 无事务 | 设计如此——driver 会报错。 |
| 绑定报 `tls.ca-file` / `tls.cert-file` / `tls.key-file` / `tls.server-name` 不支持 | taosWS 驱动只有 `Net` 与 `SkipVerify`，没有证书钩子 | 去掉这些键；私有 CA/mTLS 需由驱动修复后再支持，当前只能依赖系统根证书与 `tls.insecure-skip-verify`。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 7 个实例 key（`pool`、`tls` 各按一个块计）加内嵌的 `timeout` / `connect-timeout` / `retry.*` 基线 |
| 其中必填 | 1（`dsn`） |
| quickstart 前置外部依赖 | 1（TDengine 及其自带 taosAdapter） |
| "注意/坑" 条数 | 4 |

设计说明（审计台账）：
- DSN 是不透明字符串——仅参数或库名不同的两个 DSN 共享同一个桶；多端点 DSN 是
  一个桶，以首个端点命名。
- 有 `tls` 块但只映射驱动能表达的两项（`tls.enabled` → `wss`、`tls.insecure-skip-verify` →
  `skipVerify`）；`tls.ca-file`/`cert-file`/`key-file`/`server-name` 在 `Config.Validate` 被拒，
  因为 taosWS 只有 `Net` 与 `SkipVerify`、没有证书钩子。仍没有 `service-name`：taosWS 自己
  负责 DSN 内各端点间的故障转移，这是驱动限制而非遗漏。
- taosWS 在所有调用上忽略请求 context（`Connect`、`Ping`、`ExecContext`、`QueryContext`、
  `PrepareContext`），所以治理 `timeout` 与 `connect-timeout` 都无法取消
  在途调用；真正的限制是 DSN 的 `readTimeout` / `writeTimeout`（默认 5m / 10s）与 45s
  拨号握手超时。`ping-timeout` 例外：它由 starter 自己墙钟强制（`HealthCheck`），到期即返回。
- `Stmt` 只实现无 ctx 的 `Exec`/`Query` 一对：预处理语句的那一轮无法在网络上超时。
- 健康指示器每实例默认注册（`health=false` 可关）；启动探活为 opt-in（`ping=true`）。
