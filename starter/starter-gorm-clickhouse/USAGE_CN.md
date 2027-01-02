# starter-gorm-clickhouse 使用说明（参考手册）

详细使用文档。概览见 [README_CN.md](README_CN.md)。所有行为声明均已对照源码
（`starter.go`、`config.go`、`starter_test.go`）与可运行示例
[examples/basic/](examples/basic/)、[examples/discovery/](examples/discovery/)、
[examples/governance/](examples/governance/)、[examples/observability/](examples/observability/)、
[examples/load/](examples/load/)（docker 门控 `check.sh`）核实。**ClickHouse 连接语义以驱动为准** ——
[ClickHouse/clickhouse-go/v2](https://github.com/ClickHouse/clickhouse-go/v2)，经
[gorm.io/driver/clickhouse](https://github.com/go-gorm/clickhouse)；GORM 语义见
[gorm 文档](https://gorm.io/docs/)。共享的 wrapper 生命周期、连接池/observe/health
接线与实例级 Driver 装配见 [gormcore](../starter-gorm/USAGE_CN.md)，此处不再重复。

**激活条件**：`backend=clickhouse` 的 `spring.gorm` 条目注册一个名为 `<条目名>`
的 `*gormcore.DB` bean（外加配对的 `health.Indicator`）。指向其他后端的条目由各自的 starter 认领。没有条目时 starter 不注册任何东西（`starter_test.go:TestClickhouseNotTriggered`）。

---

## 1. 完整工程示例

一个直连 ClickHouse 的服务（`primary` 实例），跑 AutoMigrate（MergeTree）/CRUD/批量插入冒烟；
发现、治理、可观测与压测各在兄弟示例中（`examples/discovery/` 等）。文件树（与
[examples/basic/](examples/basic/) 同构）：

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
├── docker-compose.yml   # 取自 examples/basic/docker-compose.yml（clickhouse-server:24）
└── check.sh             # 取自 examples/basic/check.sh
```

**go.mod**（关键依赖）：

```
require (
    go-spring.org/cloud                 v0.0.0
    go-spring.org/spring                v1.3.4
    go-spring.org/starter-gorm          v0.0.0
    go-spring.org/starter-gorm-clickhouse v0.0.0
)
```

**main.go**（节选自 `examples/basic/main.go`）—— 注意 ClickHouse 特有的建模：

```go
package main

import (
    "context"
    "fmt"

    "go-spring.org/cloud/smoke"
    "go-spring.org/spring/gs"
    gormcore "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-clickhouse"
)

// ClickHouse 不像 OLTP 引擎那样强制唯一索引 —— 不用 `uniqueIndex`。
// AutoMigrate 必须显式给引擎。
type KV struct {
    ID    uint64 `gorm:"primaryKey"`
    Key   string `gorm:"column:kkey"`
    Value string `gorm:"column:vvalue"`
}

func (KV) TableName() string { return "kv" }

type Service struct {
    DB *gormcore.DB `autowire:"primary"`
}

func main() {
    gs.Provide(&Service{}).As[gs.Rooter]()

    smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
    Service *Service `autowire:""`
}) {
    clickhouseCRUD(ts.Service.DB)
}

func clickhouseCRUD(db *gormcore.DB) {
    var version string
    if err := db.Raw("SELECT version()").Scan(&version).Error; err != nil {
        smoke.Fail("query version: %v", err)
    }
    if err := db.Migrator().DropTable(&KV{}); err != nil {
        smoke.Fail("drop table: %v", err)
    }
    if err := db.Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)").AutoMigrate(&KV{}); err != nil {
        smoke.Fail("auto migrate: %v", err)
    }
    if err := db.Create(&KV{ID: 1, Key: "key", Value: "value"}).Error; err != nil {
        smoke.Fail("create: %v", err)
    }
    var got KV
    if err := db.First(&got, "kkey = ?", "key").Error; err != nil {
        smoke.Fail("first: %v", err)
    }
    batch := []KV{
        {ID: 2, Key: "k2", Value: "v2"},
        {ID: 3, Key: "k3", Value: "v3"},
    }
    if err := db.Create(&batch).Error; err != nil {
        smoke.Fail("batch create: %v", err)
    }
    var count int64
    if err := db.Model(&KV{}).Count(&count).Error; err != nil {
        smoke.Fail("count: %v", err)
    }
    fmt.Printf("gorm-clickhouse: version=%s count=%d (AutoMigrate/CRUD/Batch OK)\n", version, count)
}
```

**conf/app.properties**（复制自 `examples/basic/conf/app.properties`）：

```properties
spring.gorm.primary.backend=clickhouse
spring.gorm.primary.user=default
spring.gorm.primary.password=
spring.gorm.primary.addr=127.0.0.1:9000        # native 协议端口
spring.gorm.primary.db=default
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.conn-max-idle-time=5m
spring.gorm.primary.ping-timeout=1500ms
spring.gorm.primary.slow-threshold=200ms
# TLS（此处关闭；冒烟服务器为明文）。开启安全 native 连接：
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.insecure-skip-verify=false
# spring.gorm.primary.tls.ca-file=/path/ca.pem
# spring.gorm.primary.tls.cert-file=/path/client-cert.pem   # 支持 mTLS
# spring.gorm.primary.tls.key-file=/path/client-key.pem
```

**docker-compose.yml** —— 双端口 + 健康检查的 ClickHouse 24：

```yaml
services:
  clickhouse:
    image: clickhouse/clickhouse-server:24
    ports: ["127.0.0.1:9000:9000", "127.0.0.1:8123:8123"]
    ulimits: { nofile: { soft: 262144, hard: 262144 } }
    healthcheck:
      test: ["CMD-SHELL", "wget --spider -q localhost:8123/ping || exit 1"]
      interval: 3s
      retries: 60
```

**验证**：

```bash
./check.sh                                # 起 compose + 冒烟（自断言，打印 SMOKE OK）
# 或：docker compose up -d && go run .    # 打印 "gorm-clickhouse: version=... count=3 (... OK)" 与 "SMOKE OK"
```

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-gorm-clickhouse
  └─ init(): gs.Module(gs.OnProperty("spring.gorm"), ...)   —— 注册在 starter.go
gs.Run()
  ├─ conf.BindByBackend 绑定 backend 指向本方言的条目，每个条目一份 Config，
  │    并调用 Config.Validate（addr 或 service-name 必须设其一）
  ├─ newClient（注入 *outbound.Runtime；按 ${driver} 选 Driver）→ DefaultDriver.CreateClient：
  │    build(ctx, c, runtime)
  │    ├─ useDiscovery = runtime.UsesDiscovery(c.ServiceName)
  │    ├─ useNative = useDiscovery || TLS.Enabled
  │    │    native: ch.Options{Addr, Auth, Dial/ReadTimeout}
  │    │      + opts.TLS = security.BuildClient()          （TLS 开启时）
  │    │      + seed = 首个存活端点；Addr = [seed]     （discovery 时）
  │    │      + DialContext 承载本轮 connect 预算；discovery+TLS 时由 tls.Dialer 完成握手
  │    │      + OpenEndpoint(addr)：Options 拷贝、Addr=[addr] → ch.OpenDB
  │    │      → clickhouse.New(Config{Conn: ch.OpenDB(opts), SkipInitializeWithVersion: true})
  │    └─ 直连路径：clickhouse.New(Config{DSN, SkipInitializeWithVersion: true})（无 TLS、无 discovery）
  │    gormcore.Open：gorm.Open → applyPoolSQL（连接池旋钮）→ observe 插件
  │      （db.system=clickhouse）+ resilience 回调（服务标签
  │      "gorm:clickhouse:<service-name|addr>"）→ *DB bean，名为 <entry>
  ├─ ping 时启动探测：gormcore.StartupPing（HealthCheck → Ping，受 ping-timeout 约束）
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close)；health=true 时
  │    Provide health.Indicator "gorm:clickhouse:<name>"
  └─ SIGTERM → DB.Close(): 关 exec.Close（发现条目还有 txExec.Close）→ closers → 关闭所有端点池
```

为什么有两条路径（源码注释）：URL 风格 DSN 既表达不了自定义
`*tls.Config`，也表达不了 discovery 拨号器 —— 任一出现都强制走 native `ch.OpenDB`
构造；否则保持原来的 DSN 路径。

### 2.2 Discovery 寻址 —— 每端点一个池

`database/sql` 自己决定一条语句用哪条物理连接，单池无法按轮遵守地址。设置
`service-name` 后，`build` 解析首个存活端点作为 SEED，在其上打开 gorm（构造期不连库：
gorm 自动 ping 已关闭，驱动 `SELECT version()` 探测已跳过），并把 `OpenEndpoint(addr)` 交给
gormcore：把 `Addr = [addr]` 的 `Options` 拷贝喂给 `ch.OpenDB`。治理 executor 每轮选
一个 peer，路由 `gorm.ConnPool` 在该 peer 自己的 `*sql.DB` 上执行语句 —— 重试重新选点、
端点重发布被跟随、离开端点的池被回收。`ch.Options.DialContext` 不再选点，只把本轮的
connect 预算带到拨号上；discovery+TLS 时它同时用 `tls.Dialer` 完成握手（clickhouse-go
在 `DialContext` 与 `Options.TLS` 都设时优先前者）。

设置 `service-name` 后配置的 `addr` 永远不会被拨号 —— `addr`/`service-name` 二选一在绑定期
`Validate` 校验；与路由中的 `service-name` 同配的 `addr` 会被忽略并告警（家族统一规则
`discovery.Addressing`），所以 examples/discovery/ 的 discovery 实例不配 addr。mesh 模式下
直接使用配置的 Addr（sidecar 负责 discovery+LB），但 TLS 仍可能强制走 native 路径。

### 2.3 一次查询的逐层走读

`db.WithContext(ctx).Raw("SELECT version()").Scan(&v)`：

1. gormcore 的 `ApplyCallbacks` 已把 `gorm:raw` processor 替换为 resilience 回调。回调调用
   observe 插件的 `Plugin.Operation(tx, "raw")` 构造 `chain.Operation`（名称、
   `db.system=clickhouse`、`db.operation`、SQL 与访问 tag；插件在共享 statement 的
   dry-run session 上空跑方言 processor 取 SQL），并把它显式传给 `chain.Run`（不挂在
   ctx 上）。
2. `runtime.ExecutorFor` 组装的 executor 链运行该操作：治理的 timeout/retry/breaker，放火时
   含 fault 注入器；`gorm.ErrRecordNotFound` 视为成功。
3. 原 processor：路由 ConnPool 选中本轮端点池 → native 协议握手（设了 `opts.TLS` 或
   discovery+TLS 的 `DialContext` 则加密）→ 查询。
4. executor 链最外层的 outbound observe 层发射信号：call span（db.system=clickhouse）、
   call 级 `db.client.operation.duration`、attempt 级 `db.client.attempt.duration`、
   `db.client.active_requests`，以及那一条访问日志（错误 → Warn；无 SQL 的成功 → Info；
   带 SQL 的成功 → Debug）。

---

## 3. 逐 key 行为参考

key 位于 `spring.gorm.<name>.*`。共享 key 见
[gormcore USAGE §3](../starter-gorm/USAGE_CN.md) 的逐 key 表。

### 3.1 连接 key（`config.go`）

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|---------|
| `driver` | string | `""` | 按 bean 名选择 `Driver`；空 = 容器中的默认 `DefaultDriver`。 | 指定不存在的 bean → 构造失败。 |
| `addr` | string | "" | **native** 协议的 host:port（通常 9000 —— 不是 HTTP 的 8123）。⚠ `addr`/`service-name` 二选一强制（绑定校验）。 | 填了 HTTP 端口 → 握手乱码 / 首次查询（或 `ping=true` 时启动探测）失败。两者皆空 → "one of addr or service-name must be set"。 |
| `user` | string | "default" | DSN userinfo / `ch.Auth.Username`。 | 用户错 → 首次查询（或 `ping=true` 时启动探测）认证失败。 |
| `password` | string | "" | DSN userinfo / `ch.Auth.Password`。 | — |
| `db` | string | "default" | DSN path / `ch.Auth.Database`。 | 库不存在 → 首次查询（或 `ping=true` 时启动探测）失败。 |
| `dial-timeout` | duration | 0 | DSN `dial_timeout=2s`（Go duration 字符串，不截断）/ `ch.Options.DialTimeout`。 负值在绑定期报错。 | 太小 → 冷集群拨号超时。 |
| `read-timeout` | duration | 0 | DSN `read_timeout=30s` / `ch.Options.ReadTimeout`。⚠ 长分析查询需要足够大或不设。 负值在绑定期报错。 | 太小 → 大 SELECT 中途中断。 |

### 3.2 TLS 块（`tls.*`，共享 security.TLSConfig，config.go:52）

与 sqlserver（DSN 参数）不同，ClickHouse 的 TLS 是真正的 `*tls.Config`：开启后
**把 starter 切到 native 驱动路径**（`useNative`，starter.go:157），设置
`opts.TLS = c.TLS.BuildClient()` —— **从不发出 `secure_connection` / `https` DSN 参数**。
此处六个 key 全部有效：

| Key | 默认值 | 行为 |
|-----|--------|------|
| `tls.enabled` | false | 开 → native 路径 + `opts.TLS`。不可读的 `ca-file` 在任何拨号*之前*就让 build 失败（starter_test.go 钉死）。 |
| `tls.ca-file` | "" | 验证服务端的根 CA 包（`RootCAs`）。 |
| `tls.cert-file` + `tls.key-file` | "" | 客户端密钥对 —— 本方言**可表达 mTLS**（security `Build()` 两者都加载）。 |
| `tls.server-name` | "" | 覆盖对服务器证书校验的名字 —— 按 IP 拨号时有用；未设时由拨号地址主机推断。 |
| `tls.insecure-skip-verify` | false | 仅限开发的逃生门。 |

### 3.3 Discovery keys（来自 Common）

`service-name`（激活 resolver 拨号器）、`scheme`、`discovery`（backend bean 名）—— 见 gormcore 的逐 key 表。⚠ 设了 `service-name` 后 `addr` 不参与 —— `opts.Addr` 由种子端点填充；仍配了 `addr` 会被忽略并告警。

### 3.4 方言陷阱（ClickHouse 是 OLAP）

- 无多语句事务 —— `db.Transaction(...)` 不是正确的工具；批量写入 + 引擎自身的异步
  语义才是（见 [文档](https://clickhouse.com/docs)）。
- 不强制唯一索引；`uniqueIndex` tag 只是装饰（examples/basic/ 特意省略）。
- `AutoMigrate` 需要引擎：传 `gorm:table_options`（如
  `ENGINE=MergeTree ORDER BY (id)`），照 examples/basic/ 做。

---

## 4. 验证与故障演练

### 4.1 演练：TLS 开/关

1. 基线：按 §1 原样运行（明文 9000）—— 往返 OK。
2. 未开 TLS 的服务器上开 TLS：

```properties
spring.gorm.primary.tls.enabled=true
```

3. `go run .` → native 路径握手挂起/失败，**首次查询失败**（`ping=true` 时启动探测在 `ping-timeout` 内失败）——
   证明 TLS 确实生效（走了 native 路径），而不是静默空转。
4. 对接开了 TLS 的服务器（`clickhouse/clickhouse-server:24` 配 TLS，端口 9440）：
   设 `addr=<host>:9440`、`tls.enabled=true`，加 `tls.ca-file`/`tls.server-name`；
   往返恢复。再加 `cert-file`+`key-file` 即要求 mTLS（本方言六个 key 全活）。
5. 翻回 `tls.enabled=false` + 原地址 —— 明文 DSN 路径重连（顺带演练了 §2.1 的双路径
   切换）。

### 4.2 验证 discovery 寻址

`examples/discovery/` 的 `discovery` 实例不配 `addr`；冒烟打印
`discovery: clickhouse resolved via backend -> version=...` 与
`discovery switch: endpoint republished ... gorm followed live`，证明地址来自 backend，
且运行中重发布端点会被下一条语句跟随。扩容 backend 端点后，后续治理轮会落在新端点
（每轮 Pick 一次，并在该端点自己的池上执行）。

### 4.3 Resilience 热加载演练（examples/governance/）

示例用三个 `source.FileSource` 读 `conf/{timeoutretry,breaker,ratelimit}.properties`，
运行中改写规则文件验证 timeout/retry、熔断与限流热加载：

```bash
./check.sh                                   # 起 compose + 冒烟（自断言，打印 SMOKE OK）
# 或：cd examples/governance && docker compose up -d && go run .
```

冒烟先把慢查询（`SELECT sleep(0.5)`）在 20ms 超时规则下打成 `ErrCallTimeout`/`DeadlineExceeded`，
再用阈值 1 的熔断规则让下一次调用以 `ErrCircuitOpen` 快速失败，最后用 rate-limit=2 的规则
打出一部分 `ErrRateLimited`；每条规则都靠改写 `conf/*.properties` 生效，不用重启。
（`examples/load/` 是独立的压测示例，操作保持纯读 `SELECT 1`，理由见其 `load/main.go` 注释。）

### 4.4 可观测（examples/observability/）

`examples/observability/` 引入 `starter-otel` + `starter-actuator`：配置
`spring.observability.trace.exporter=stdout`、`spring.observability.metrics.port=0`，
actuator 在 `127.0.0.1:9370` 暴露 `/metrics`。冒烟执行一次 Create（带 MergeTree 表引擎）
后自断言并打印 `observability OK: db metrics + pool stats ...`：`/metrics` 上有
`db_client_operation_duration_seconds_count{db_system="clickhouse",db_operation="create"}`，
stdout 有 `db.system=clickhouse` 的 span，输出里有 `_app_gorm_access` 访问日志。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 启动失败："one of addr or service-name must be set" | 两者皆空 | 设置其一（绑定校验）。 |
| 握手乱码 / 查询立即失败 | `addr` 指向 HTTP 端口 8123 而非 native 9000 | 用 native 端口。 |
| 开 TLS 后连接失败（`ping=true` 时启动探测，否则首次查询） | 该端口的服务器未开 TLS | §4.1：换 9440 + tls keys，或关闭。 |
| 大分析查询中途中断 | `read-timeout` 太小 | 调大或保持 0。 |
| `AutoMigrate` 失败（缺 ENGINE） | ClickHouse 要求表引擎 | `Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)")`。 |
| 事务代码报错 / 无效果 | ClickHouse 无多语句事务 | 批量写入；见 §3.4。 |
| 有 uniqueIndex tag 仍出现重复行 | ClickHouse 不强制唯一索引 | 在写入/模型层去重。 |
| discovery 实例连不上 | backend 标签不匹配 / 服务未注册 | 核对 bean 名与 `discovery` key。 |
| TLS 通但证书主机名不匹配 | 按 IP 拨号（`tls.server-name` 未设时按拨号地址主机推断） | 设 `tls.server-name`（本方言有效）。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 方言特有 key | 8 个 value tag（7 个连接 key + `tls` 块；块内 6 个 key；共享 key 见 gormcore USAGE） |
| 必填 | 0 硬性（`addr` 或 `service-name` 由绑定期 `Validate` 校验） |
| quickstart 外部依赖 | 1（ClickHouse，docker） |
| 死绑定 key | 0 |
| "注意/坑" 条数 | 5 |

设计嫌疑：DSN 与 native 双构造路径使 TLS/discovery 行为与纯 DSN 方言分叉 —— 在配置
面上不可见。"discovery 路径上哑 `addr` 仍填充 `opts.Addr`"已关闭：发现臂用种子端点填
`opt.Addr`，examples/discovery/ 因此不配 `addr`；同一 `read-timeout` key 在两条路径上都
解析为 Go duration，语义相同。
