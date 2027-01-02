# starter-gorm (gormcore) 使用说明 — 参考手册

所有 gorm 方言 starter(mysql、postgresql、sqlite、sqlserver、clickhouse)背后的共享脚手架的
详细使用参考。应用不直接 import 本模块——import `starter-gorm-<dialect>` 即可获得本文档的
全部能力。所有行为声明均经本模块源码核对(`gorm.go`、`open.go`、`module.go`、
`health.go`、`observe/plugin.go`、`resilience/callbacks.go`)并锚定
`starter-gorm-mysql/examples/` 下可运行的示例。**GORM 语义(模型、关联、事务、migrator)见
[gorm 官方文档](https://gorm.io/docs/)**——以下全部是 go-spring 增量:装配、配置绑定、
可观测、服务治理、健康检查、停机。**

本文档是**唯一共享参考**;各方言 USAGE 只写自己的 DSN/TLS/服务发现 key,其余指向这里。

---

## 1. 完整工程示例

一个使用 gorm 接入 MySQL、带健康探针、指标、trace 与运行期故障注入的真实服务。文件树:

```
demo/
├── go.mod
├── main.go
├── dao.go
├── conf/
│   ├── app.properties
│   └── governance.yaml
```

**go.mod**(关键依赖):

```
require (
    gorm.io/gorm                latest
    gorm.io/driver/mysql        latest
    go-spring.org/spring         v1.3.x
    go-spring.org/starter-gorm-mysql latest  // 传递引入 starter-gorm (gormcore)
    go-spring.org/starter-actuator latest   // 可选:探针 + /metrics
    go-spring.org/starter-otel     latest   // 可选:真实 trace/指标导出
)
```

**main.go**:

```go
package main

import (
    "demo/dao"

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-gorm-mysql" // 注册 backend=mysql 的 spring.gorm 条目
    _ "go-spring.org/starter-otel"
)

func main() {
    gs.Provide(&dao.Repository{}).As[gs.Rooter]()
    gs.Run()
}
```

**dao.go**——应用的全部数据访问面:

```go
package dao

import (
    "context"

    "go-spring.org/cloud/governance/dataplane/outbound"
    "go-spring.org/spring/gs"
    gormcore "go-spring.org/starter-gorm"
    StarterGormMySQL "go-spring.org/starter-gorm-mysql"
    "gorm.io/gorm"
)

// User 演示模型(gorm 语义:https://gorm.io/docs/models.html)。
type User struct {
    ID    uint   `gorm:"primaryKey"`
    Email string `gorm:"size:128;uniqueIndex"`
    Name  string `gorm:"size:64"`
}

// Repository 按名注入 "primary" 实例。bean 类型是共享的 gormcore.DB
// （内嵌 *gorm.DB，所有 gorm 方法原样提升），所有方言 starter 共用同一类型。
// 第二个实例("replica")用 autowire:"replica"；每个实例各自贡献 health indicator。
type Repository struct {
    DB *gormcore.DB `autowire:"primary"`
}

// 实例级扩展点：每个方言 starter 都提供 Driver bean 接口，由条目的 ${driver}
// 键按 bean 名选择。自定义 Driver 包装内置 DefaultDriver，对返回的
// *gormcore.DB 做定制（例如额外 gorm 插件、callback）。
type corpDriver struct{ StarterGormMySQL.DefaultDriver }

func (corpDriver) CreateClient(ctx context.Context, name string, c StarterGormMySQL.Config, runtime *outbound.Runtime) (*gormcore.DB, error) {
    db, err := (StarterGormMySQL.DefaultDriver{}).CreateClient(ctx, name, c, runtime)
    if err != nil {
        return nil, err
    }
    if err := db.Use(corpPlugin{}); err != nil {
        _ = db.Close()
        return nil, err
    }
    return db, nil
}

func init() {
    gs.Provide(func() StarterGormMySQL.Driver { return corpDriver{} }).Name("corp")
}

// PoolStats 不依赖 OTel 暴露运行期连接池水位。
func (r *Repository) PoolStats() (open, inUse, idle int) {
    st := r.DB.Stats()
    return st.OpenConnections, st.InUse, st.Idle
}
```

**conf/app.properties**——完整共享面(方言自身的 `user/password/addr/db/tls/...`
key 见各方言 USAGE):

```properties
# --- gorm mysql 实例 "primary"(方言 key 略)-------------------------------
spring.gorm.primary.backend=mysql
spring.gorm.primary.user=root
spring.gorm.primary.password=123456
spring.gorm.primary.addr=127.0.0.1:3306
spring.gorm.primary.db=test
spring.gorm.primary.driver=corp      # 自定义 Driver bean（见 dao.go）

# 节选的共享 key(完整逐 key 表见 §3):
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.conn-max-idle-time=5m
spring.gorm.primary.ping-timeout=1500ms
spring.gorm.primary.slow-threshold=200ms

# --- actuator(聚合每个 gorm 实例的 health indicator)--------------------
spring.actuator.addr=:9370

# --- 可观测(starter-otel)-------------------------------------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0        # /metrics 仅经 actuator

# --- 服务治理(运行期故障注入 / 熔断 / 重试)-------------------------------
# NOTE: governance RULES go in conf/{timeoutretry,breaker,ratelimit}.properties, wired by examples/governance/source.go (see cloud/governance/capability/source's USAGE).
spring.governance.client.resilience.error-threshold=20
spring.governance.client.resilience.open-duration=5s
spring.governance.client.resilience.max-retries=1
spring.governance.client.resilience.timeout=500ms
# 端点选择走同一个标签：`gorm:mysql:orders-db` 命中的 spring.governance.client.loadbalance.services[N].balancer /
# request-failures / suspend-for 会整条重建该 entry 的链路
# （见 cloud/governance/README.md §3.1）。
```

每个走发现拨号的方言都在构造期注入 `*outbound.Runtime`，由 `Common.NewPickPool`
调用 `runtime.DiscoveryResolver(...)` 解析后端、再调用
`runtime.LoadBalance.Chain(resolver, service)` 把受治理的链注册到该 entry 的服务
标签——也就是它保护策略用的同一个标签——于是 `balancer` / `request-failures` /
`suspend-for` 会**整条重建**（全新的 balancer、tracker 与池），不用重启、不用重建客户端。
每一轮用该轮的成败结算选中的 peer，所以 `request-failures`/`suspend-for` 摘的是**反复失败**的
实例（含拨号失败），重试会绕开它重新选点。直连（只配 `addr`/`host`）的 entry 没有候选集，
这些 key 对它无效。

前置外部依赖(docker):

```bash
docker run -d --name mysql -e MYSQL_ROOT_PASSWORD=123456 -e MYSQL_DATABASE=test -p 3306:3306 mysql:8
docker run -d --name jaeger -p 16686:16686 -p 4317:4317 jaegertracing/all-in-one:1.76.0
```

**验证**:

```bash
go run .                                        # 容器启动;完成装配（默认首次查询才连接，除非 ping=true）
curl -s :9370/readyz                            # UP,包含 gorm:mysql:primary
curl -s :9370/metrics | grep db_client_operation_duration
# Jaeger UI:http://127.0.0.1:16686 —— service "demo",每个操作一个 "query" span
```

---

## 2. 装配与时序

### 2.1 bean 生命周期时间线

```
import starter-gorm-mysql
  └─ init: gs.Module(gs.OnProperty("spring.gorm"))   [前缀判定:任一条目即触发]
        └─ 注册写在该 starter(本文件)里,构造仍共享在 gormcore
gs.Run()
  ├─ 配置绑定:conf.BindByBackend 遍历 ${spring.gorm}(backend=mysql)→ 每个 <name> 一份 Config,
  │    绑定后调 Config.Validate(跨字段规则,如地址/服务发现二选一)
  ├─ 每个实例 <name>:
  │    ├─ newClient(注入 *outbound.Runtime;按 ${driver} 选 Driver bean,默认 DefaultDriver):
  │    │    Driver.CreateClient:
  │    │      build(ctx, c, runtime)  方言构造 DSN/dialector;处理 TLS、服务发现、service label;
  │    │                             gormcore.Open: gorm.Open → applyPoolSQL(连接池旋钮)
  │    │                             → observe 插件 → 治理:构建 executor
  │    │                             → ApplyCallbacks 替换六个 gorm processor
  │    ├─ ping 时启动探测:gormcore.StartupPing(HealthCheck → Ping,受 ping-timeout 约束)—— 在装配完成之后
  │    ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close)
  │    └─ health=false 除外 → Provide health.Indicator "gorm:mysql:<name>"(按名注入上面的 *DB,
  │       导出为 health.Indicator)  ← .Name 必须加:多实例 bean 共享类型
  │          (Indicator、*DB);没有独立名字容器会报 (Name,Type) 重复键
  ├─ bean 装配:gs 按名组装各 *DB wrapper bean
  ├─ Run / 就绪:actuator 聚合各 indicator → /readyz UP
  └─ SIGTERM:DB.Close → exec.Close(发现条目还有 txExec.Close)→ 方言 closers(注销 TLS)
     → 关闭所有端点 *sql.DB 池
```

装配由方言 `DefaultDriver.CreateClient` 调用 `gormcore.Open` 全部完成(观测 + 治理一并应用,构造函数返回时 DB 即为
完整状态,之后无人再修补),然后才探测。任一步失败(方言构建、gorm.Open、连接池、
observe 插件、治理)都会让该实例创建失败并执行方言的 closers——
地址/凭据配错在启动期暴露,而不是第一次查询时。

### 2.2 一次查询的回调链——精确顺序与设计理由

`db.Raw("SELECT ...")`(或 First/Create/Update/Delete/Row)执行:

```
gorm:query processor 链
  gorm:query  ← 已被 resilience 回调替换:
        op := plugin.Operation(tx, "query")  // observe 在共用同一 statement 的 session 上
                                             // "空跑"方言自己的 gorm:query 主体——SQL 被构造
                                             // 但不执行(名称、db.system/db.operation、
                                             // db.statement、访问 tag)
        chain.Run(ctx, exec, op, ...)        // op 显式传参,不挂在 ctx 上
          ├─ outbound observe(最外层):发射 call span、
          │    db.client.operation.duration、attempt 级 db.client.attempt.duration、
          │    db.client.active_requests,以及那一条访问日志
          └─ resilience(限流/舱壁/熔断/超时/重试)→ 每轮:
               loadbalance 选点 → fault 注入器(可能短路本次尝试)
               → 原始 gorm:query 主体:复用已构造的 SQL、执行、应用 gorm 自身
                 logger(慢查询 warn,见 slow-threshold)
```

设计理由(源码注释核对):

- **插件构造操作,outbound observe 层发射**(observe/plugin.go):observe 插件构造
  `chain.Operation`,仅此而已。包住 `gorm:query` 的 resilience 回调向插件索取该操作
  (`Plugin.Operation(tx, "query")`)并显式传给 `chain.Run`。信号由 `exec` 链最外层的
  `cloud/governance/dataplane/outbound/observe` 层发射——它能看到整次调用(含重试)——
  因此整个客户端家族只有一个发射点,不存在重复的 span / metric / 日志。
- **SQL 靠空跑取得,不重复构造**(observe/plugin.go):gorm 在 resilience 层包裹的那个
  `gorm:query` processor 内部才构造语句,声明时点并不知道它。插件在 `Initialize` 时
  捕获方言自己的 processor,在共用 statement 的 session 上先空跑一次:构造照跑,空跑
  在触达 driver 前停下,真正的执行随后复用留下的 SQL——只构造一次,且用的是 gorm 自己的
  代码而非它的副本。
- **寻址按轮进行,且每个端点一个 vendor 池**(endpoint.go):条目按 `service-name` 路由时,
  治理 executor 为每一轮选一个 peer,路由 `gorm.ConnPool` 就在该 peer 自己的 `*sql.DB` 上
  执行语句。重试会重新选点(排除本次调用已失败的 peer),因此落到另一个池;端点重发布会为新
  地址开池并回收离开的池。每端点一个池意味着 `max-open-conns` 是**每端点**预算。`PrepareStmt`
  与该路由不兼容(缓存的 `*sql.Stmt` 绑在 prepare 时的端点上),发现条目请保持关闭。
- **resilience 替换 processor 本体**(`resilience/callbacks.go` 的 `ApplyCallbacks`):其他 starter 用
  redis Hook、grpc interceptor 驱动的同一个后端中立 Executor,这里经由 gorm 回调链驱动
  ——一份共享实现替代五份方言拷贝。
- **`gorm.ErrRecordNotFound` 视为成功**(`resilience/callbacks.go` 的 `runGuard`):"查无此行"
  是正常结果不是故障,不得触发熔断(DB 侧的 redis.Nil 对应物)。
- **拒绝错误传播**(`resilience/callbacks.go` 的 callback 包装):resilience 拒绝(限流/熔断开/
  舱壁满)或 fault 注入错误会写到 `tx.Error`;真实操作错误保持 gorm 原样。
- **治理关闭时零开销**:治理 bean 始终存在(本 starter 传递链接 各策略根,治理 bean 由各自的拥有包注册),
  故"关闭"指 manager 未装弹(无匹配规则 / 无规则源),其解析出的
  executor 是透明直通——回调仍包裹但无任何行为,链路留在原地不产生成本。resilience manager
  必填——手搓的客户端(example、测试)也必须提供一个,因为容器始终提供;不带 manager 打开 DB
  是装配错误,而不是优雅降级。

### 2.3 事务

`db.Transaction(...)` 跑在 session `*gorm.DB` 上;被替换的 processor 被 session 继承,
事务内每条语句各自被观测与保护(事务整体不是独立 span)。

走发现的条目,`Begin` 会选**一个** peer 并把事务绑到该端点的池上。事务内语句用**不带寻址**的
executor 执行（不能重新选点），并被标记 `NoRetry`——事务内语句失败后事务通常已不可用,重放
最好也是浪费、最坏是错误的。peer 只在 `Commit`/`Rollback` 结算一次。因此事务不会在端点间
迁移流量,只有事务外的语句会。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.gorm.<name>.*`(内嵌 `Common`,与方言自身字段同级绑定);
条目的 `backend` 决定哪个方言 starter 认领它。`Common` 段共 12 个 key
(`PoolSettings` 8 个 + `service-name`/`discovery`/`scheme`/`retry-writes`),加 `backend` 判别键
即下表 13 行;sqlite 只嵌 `PoolSettings`(8 个)并自带 `retry-writes`,不绑 discovery 三件套。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|----------|
| `backend` | string | — | **必填。** 指明认领该条目的方言(`mysql`、`postgresql`、`sqlite`、`sqlserver`、`clickhouse`)。只有该方言的 starter 绑定它,其余跳过。 | 缺失 → 点名条目的接线错误。值写错 → 没有 starter 认领,该条目静默地什么都不注册。 |
| `max-open-conns` | int | 0 | `>0` → `sql.DB.SetMaxOpenConns`;0 = database/sql 不限。 | 并发下太小 → `WaitCount` 增长、查询排队(经 `gormcore.Stats` 可见)。 |
| `max-idle-conns` | int | 0 | `>0` → `SetMaxIdleConns`;0 = database/sql 默认(2)。 | 高 QPS 下 0 → 反复重连抖动;> max-open 会被 database/sql 收敛。 |
| `conn-max-lifetime` | duration | 0 | `>0` → `SetConnMaxLifetime`;0 = 不限。 | 0 且 LB 静默丢弃空闲连接 → 运行中期报 stale connection。 |
| `conn-max-idle-time` | duration | 0 | `>0` → `SetConnMaxIdleTime`;0 = 不限。 | 主要与上面 lifetime 联动。 |
| `ping-timeout` | duration | 1500ms | 启动连通性探测(`PingContext`)的时限——仅 `ping=true` 时执行。gorm 的自动 ping 已关闭，所以这是构造期唯一的连库检查。`<=0` 回落 1500ms。 | 太小 → 冷启动 DB 时启动失败;太大 → DB 宕机时启动缓慢。 |
| `slow-threshold` | duration | 0 | 安装 warn 级 gorm logger,输出经 **go-spring.org/log**(`log.Warn`,TagAppDef)转发——进配置的 appender,而非裸 stdout。`>0` 记录慢于该阈值的查询;`0` 关闭慢查询日志,SQL 错误仍会经同一 logger 上报。⚠ 消息体是 GORM 的单行文本,不是结构化字段。 | `0` → 无慢日志;要结构化字段 → 消息体是纯文本(改用访问日志)。 |
| `service-name` | string | — | 切换为服务发现寻址:客户端在首个存活端点上打开,之后每个治理轮选一个 peer 并在它自己的池上执行（重试重新选点;端点重发布会跟随并回收旧池）。设置后 `addr`（postgresql/sqlserver 为 `host`）被忽略——发现示例不配它,配了会告警。mesh 模式(`GS_MESH_MODE=on`)下 sidecar 接管发现,`addr`/`host` 原样使用。⚠ `max-open-conns` 变成每端点预算;此模式下 `PrepareStmt` 不受支持。 | 不设且无 `addr`/`host` → 方言绑定校验报错("one of addr or service-name must be set",或 host 版本)。 |
| `scheme` | string | — | 把发现收窄到单一传输 scheme(如 `tls`)。⚠ 未设 `service-name` 时为死 key(仅在此时被读取)。 | 设了但无 service-name → 静默忽略。 |
| `discovery` | string | — | 选择解析 `service-name` 的已注册 discovery 后端。没有家族级回退:条目自己命名后端。⚠ 未设 `service-name` 时为死 key。 | service-name 已设但未配置或名字无对应 bean → 启动报错；设了但无 service-name → 静默忽略。 |
| `ping` | bool | false | 可选启动探测：装配完成后 `gormcore.HealthCheck` 在 `ping-timeout` 内单次 ping，库不可达则启动失败。默认关：构造期不连库——gorm 的自动 ping 已关闭，mysql/clickhouse 的 `SELECT VERSION()` 探测已跳过——未就绪的后端到首次使用才暴露。⚠ mysql/clickhouse 下，驱动按服务器版本设置的 migrator flag（MariaDB / 旧 MySQL、ClickHouse < 20.4 / 21.11）不会生效；需要时提供自定义 `Driver` bean。SQLite 仍会在构造期打开本地文件并读 `sqlite_version()`。 | 期待 fail-fast 却没开 → 启动"成功"，首个查询失败。 |
| `health` | bool | true | 为实例注册 `gorm:<dialect>:<entry>` 健康指示器;false 让它不卷入聚合健康。 | false → 无指示器 bean,不再上报该 DB 的就绪。 |
| `retry-writes` | bool | false | 解除写语句（create/update/delete/raw）的不重试保护：只有设为 true，治理 `retry.*` 才会重跑写语句；查询类不受限。 | 默认写语句不重试；设为 true 后重复执行由配置者负责。 |

死 key 说明:对 **sqlite** 而言整个发现三件套(`service-name`/`scheme`/`discovery`)
结构性不适用:其 Config 只嵌 `PoolSettings`,这些 key 不会被绑定(设置后静默忽略)。

---

## 4. 验证与故障演练

### 4.1 observe 信号(逐操作)

gorm 插件只构造每个操作的身份;信号由 executor 链最外层的 outbound observe 层
发射(见 §2.2)。import starter-otel 后(配置见 §1):

- **span**:每操作一个,以操作种类命名(`query`/`create`/`update`/`delete`),属性
  `db.system=mysql`、`db.operation`、SQL 语句与 `status`;查 Jaeger
  (`http://127.0.0.1:16686`,service = 你的 `spring.observability.service-name`)。
- **指标**:直方图 `db.client.operation.duration`(整次调用,含重试与退避)与
  `db.client.attempt.duration`(单次下游尝试),均带 `db.system`、`db.operation`、
  `status` 标签;另有在途计数器 `db.client.active_requests`:

```bash
curl -s :9370/metrics | grep -E 'db_client_(operation|attempt)_duration'
```

- **访问日志**:tag `_app_gorm_access`,每操作一条结构化记录——system、operation、
  status、duration、error,以及 gorm 生成后的 SQL 语句(按 512 字节截断)。
  错误 → Warn;无 SQL 的成功 → Info;带 SQL 的成功 → Debug。

```bash
go run . 2>&1 | grep _app_gorm_access
```

### 4.2 慢日志演练

1. 配置 `slow-threshold=200ms`(如 §1)。
2. 触发一条慢查询(需作为独立语句执行):

```bash
# 经你应用的 SQL 入口,或加一个调试 handler 执行:
#   db.Raw("SELECT SLEEP(1)").Scan(&x)
```

3. 预期约 1s 后经 **go-spring.org/log**(TagAppDef,消息体为纯文本)出现一条 gorm 慢查询 warn。
   同一条查询无论阈值如何也会出现在访问日志 / 时长直方图中。

### 4.3 健康翻转演练(停库 → readiness 变 DOWN)

```bash
go run . &                              # 或你的常驻模式
curl -s :9370/readyz                    # 200 UP —— 包含 gorm:mysql:primary
docker stop mysql                       # 停掉数据库
curl -s :9370/readyz                    # 503 DOWN —— 实例级 indicator
                                        # (连接池 PingContext)失败
docker start mysql && sleep 3
curl -s :9370/readyz                    # 库恢复后回到 200
```

indicator 名为 `gorm:<dialect>:<name>`(如 `gorm:mysql:primary`);actuator 的
`/health` 展示组件明细。健康检查**不经过**回调链:直连实例委托 `Ping` 直接
`sqlDB.PingContext`,发现条目经 `HealthCheck` 的 `router.Ping` 探测当前选中的
一个存活端点;因此探针失败不会触发 resilience 熔断。

### 4.4 故障 / resilience 演练(免重启)

实跑示例见 [starter-gorm-mysql/examples/governance](../starter-gorm-mysql/examples/governance/)：
它用三个 `source.FileSource` 读 `conf/{timeoutretry,breaker,ratelimit}.properties`
（见 cloud/governance/capability/source 的 USAGE_CN.md；`examples/governance/source.go`
是现成写法），运行中改写规则文件即生效：

1. `./check.sh`（起 MySQL 并跑冒烟）或 `docker compose up -d && go run .`。
2. timeout/retry：把 timeout 压到 20ms，慢查询以 `ErrCallTimeout`（或
   `context.DeadlineExceeded`）失败；恢复 2s 后通过。
3. breaker：阈值 1 的规则在超时失败后打开熔断，后续调用在 SQL 前以
   `ErrCircuitOpen` 快速失败；推送新的 breaker 文档重置熔断表。
4. rate limit：运行中推入 rate-limit=2 的规则，突发调用中部分以
   `ErrRateLimited` 拒绝。
5. 故障注入走 `spring.fault.client.rules[]`（如 `service`、`rate`、`error`，并带
   `spring.fault.run-id`；见 cloud/governance 的 USAGE）：被注入的尝试在 SQL 执行前
   短路，错误落到 `tx.Error`，访问日志和 `db.client.operation.duration` 的错误
   status 桶里可见。

### 4.5 连接池验证

`gormcore.Stats(db)` 返回 `(sql.DBStats, error)`、`(*gormcore.DB).Stats()` 直接返回
`sql.DBStats`（发现条目为各端点池之和）——不依赖 OTel——在调试端点暴露它,压测时观察
`OpenConnections`/`InUse`/`WaitCount`(`examples/load/` 压测环驱动的正是这个循环)。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动失败含 `startup ping failed`（外层 `failed to create gorm client`） | `ping-timeout` 内 DB 不可达/凭据错误 | 仅 `ping=true` 时抛出;修 addr/凭据,冷启动调大 `ping-timeout`。这是有意的 fail-fast,不是 bug。 |
| 一个 bean 都没注册 | 无任何 `spring.gorm` 条目——`OnProperty(prefix)` 未触发 | 至少加一个实例块;默认不装配。 |
| 条目存在却没有 bean | 该条目的 `backend` 指向的方言 starter 没被 import | import 对应的 `starter-gorm-<dialect>`(或修正 `backend` 值)。 |
| 容器报 duplicate beans | 又 Provide 了未 `.Name` 的 `*DB`/`health.Indicator` | 不要自行 Provide DB bean;DB bean 按条目名命名(如 `primary`),health indicator 名为 `gorm:<dialect>:<entry>`(各 dialect starter 的 `gs.Module` 注册)。 |
| 注入报 "not a simple value"/类型不匹配 | 注入 `*gorm.DB` 而非 wrapper | autowire 共享的 `*gormcore.DB` bean；它内嵌 `*gorm.DB`。 |
| 无 db.* span/指标/访问日志 | 未 import starter-otel | import starter-otel;observe 插件始终安装,provider 就绪时每个操作都会声明自己的身份。 |
| 慢查询行是纯文本 | `slow-threshold` 把 GORM 的 warn 输出经 go-spring.org/log 转发,但消息体是 GORM 单行文本 | 按消息过滤;要结构化慢日志改用访问日志。 |
| 查询被 rate-limited/circuit-open 拒绝 | 治理 resilience 生效(或 fault 放火中) | 属预期保护;查 `spring.governance.*` 配置与演练步骤(§4.4)。 |
| 运行数小时后报 stale connection | LB/防火墙掐空闲 TCP;`conn-max-lifetime=0` | 把 `conn-max-lifetime` 设为低于基础设施空闲阈值。 |
| "正常 not found 会触发熔断"——不会 | `gorm.ErrRecordNotFound` 视为成功 | 设计如此(`resilience/callbacks.go` 的 `runGuard`);只有真实错误喂熔断。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 共享配置 key | 11（`Common`；`backend` 为分区判别键，见表） |
| 必填 | 此处 0(方言自有必填,如 mysql 的 `user`/`db`) |
| quickstart 外部依赖 | 1(数据库;全量可观测 +1 collector) |
| "注意/坑"条数 | 4 |

设计嫌疑(交审计台账):slow-threshold logger 的消息体是 GORM 纯文本(2026-08 起已改经
go-spring.org/log 转发,不再是 stdlib stdout);sqlite 方言已不再嵌入发现三件套——
只嵌 `PoolSettings`;只有逐操作 span 没有事务级 span(事务内语句仅靠
context 关联);observe 插件靠"在调用前空跑方言自己的 processor"取得 SQL
(observe/plugin.go)——不复制任何 gorm 构造代码、语句只构造一次,但确实两次调用该
processor(空跑一次 + 真正执行一次);若将来 gorm 能更早给出语句,这层绕行即可去掉。
