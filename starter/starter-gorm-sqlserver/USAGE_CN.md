# starter-gorm-sqlserver 使用说明（参考手册）

详细使用文档。概览见 [README_CN.md](README_CN.md)。所有行为声明均已对照源码
（`starter.go`、`config.go`、`starter_test.go`）与可运行示例
[examples/basic/](examples/basic/)、[examples/discovery/](examples/discovery/)、
[examples/governance/](examples/governance/)、[examples/observability/](examples/observability/)、
[examples/load/](examples/load/)（docker 门控 `check.sh`）核实。**SQL Server 连接语义以驱动为准** ——
[microsoft/go-mssqldb](https://github.com/microsoft/go-mssqldb)（经
[gorm.io/driver/sqlserver](https://gorm.io/docs/connecting_to_the_database#SQL-Server)）；
GORM 语义见 [gorm 文档](https://gorm.io/docs/)。共享的 wrapper 生命周期、连接池/
observe/health 接线与实例级 Driver 装配见 [gormcore](../starter-gorm/USAGE_CN.md)，
此处不再重复。

**激活条件**：`backend=sqlserver` 的 `spring.gorm` 条目注册一个名为 `<条目名>`
的 `*gormcore.DB` bean（外加配对的 `health.Indicator`）。指向其他后端的条目由各自的 starter 认领。没有条目时 starter 不注册任何东西（`starter_test.go:TestSqlserverNotTriggered`）。

---

## 1. 完整工程示例

一个直连 SQL Server 的服务（`primary` 实例），跑 AutoMigrate/CRUD/事务冒烟；发现、治理、
可观测与压测各在兄弟示例中（`examples/discovery/` 等）。文件树（与
[examples/basic/](examples/basic/) 同构）：

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
├── docker-compose.yml   # 取自 examples/basic/docker-compose.yml
└── check.sh             # 取自 examples/basic/check.sh
```

**go.mod**（关键依赖）：

```
require (
    go-spring.org/cloud                 v0.0.0
    go-spring.org/spring                v1.3.4
    go-spring.org/starter-gorm          v0.0.0
    go-spring.org/starter-gorm-sqlserver v0.0.0
    gorm.io/gorm                        v1.31.2
)
```

**main.go**（节选自 `examples/basic/main.go`）：

```go
package main

import (
    "context"
    "fmt"

    "go-spring.org/cloud/smoke"
    "go-spring.org/spring/gs"
    gormcore "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-sqlserver"
    "gorm.io/gorm"
)

// `key`/`value` 是 SQL Server 保留字 —— 用 gorm tag 重映射列名。
type KV struct {
    ID    uint   `gorm:"primaryKey"`
    Key   string `gorm:"column:kkey;size:64;uniqueIndex"`
    Value string `gorm:"column:vvalue;size:255"`
}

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
    sqlserverCRUD(ts.Service.DB)
}

func sqlserverCRUD(db *gormcore.DB) {
    var version string
    if err := db.Raw("SELECT @@VERSION").Scan(&version).Error; err != nil {
        smoke.Fail("query version: %v", err)
    }
    if err := db.Migrator().DropTable(&KV{}); err != nil {
        smoke.Fail("drop table: %v", err)
    }
    if err := db.AutoMigrate(&KV{}); err != nil {
        smoke.Fail("auto migrate: %v", err)
    }
    if err := db.Create(&KV{Key: "key", Value: "value"}).Error; err != nil {
        smoke.Fail("create: %v", err)
    }
    var got KV
    if err := db.First(&got, "kkey = ?", "key").Error; err != nil {
        smoke.Fail("first: %v", err)
    }
    if err := db.Transaction(func(tx *gorm.DB) error {
        return tx.Model(&KV{}).Where("kkey = ?", "key").Update("vvalue", "value2").Error
    }); err != nil {
        smoke.Fail("transaction: %v", err)
    }
    var updated KV
    if err := db.First(&updated, "kkey = ?", "key").Error; err != nil {
        smoke.Fail("first (post-tx): %v", err)
    }
    fmt.Printf("gorm-sqlserver: kv=%s (AutoMigrate/CRUD/Transaction OK)\n", updated.Value)
}
```

**conf/app.properties**（复制自 `examples/basic/conf/app.properties`）：

```properties
spring.gorm.primary.backend=sqlserver
spring.gorm.primary.user=sa
spring.gorm.primary.password=Str0ng!Passw0rd
spring.gorm.primary.host=127.0.0.1
spring.gorm.primary.port=1433
spring.gorm.primary.db=master
# 连接池 / ping / 慢日志
spring.gorm.primary.dial-timeout=5s
spring.gorm.primary.connect-timeout=10s
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.conn-max-idle-time=5m
spring.gorm.primary.ping-timeout=1500ms
spring.gorm.primary.slow-threshold=200ms
# TLS（此处关闭）。开启加密：
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.insecure-skip-verify=true
# spring.gorm.primary.tls.ca-file=/path/server-cert.pem
```

**docker-compose.yml** —— 带健康检查的 SQL Server 2022（启动慢；端口先于服务可用
打开）：

```yaml
services:
  sqlserver:
    image: mcr.microsoft.com/mssql/server:2022-latest
    ports: ["127.0.0.1:1433:1433"]
    environment: { ACCEPT_EULA: "Y", MSSQL_SA_PASSWORD: "Str0ng!Passw0rd" }
    healthcheck:
      test: ["CMD-SHELL", >-
        /opt/mssql-tools18/bin/sqlcmd -S localhost -U sa -P "Str0ng!Passw0rd" -No -Q "SELECT 1"
        || /opt/mssql-tools/bin/sqlcmd -S localhost -U sa -P "Str0ng!Passw0rd" -Q "SELECT 1"]
      interval: 5s
      retries: 40
      start_period: 30s
```

**验证**：

```bash
./check.sh                                # 起 compose + 冒烟（自断言，成功打印 SMOKE OK）
# 或：docker compose up -d && go run .    # 打印 "gorm-sqlserver: kv=value2 (... OK)" 与 "SMOKE OK"
```

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-gorm-sqlserver
  └─ init(): gs.Module(gs.OnProperty("spring.gorm"), ...)   —— 注册在 starter.go
gs.Run()
  ├─ conf.BindByBackend 绑定 backend 指向本方言的条目，每个条目一份 Config，
  │    并调用 Config.Validate（host 或 service-name 必须设其一；tls.cert-file/key-file 绑定期拒绝）
  ├─ newClient（注入 *outbound.Runtime；按 ${driver} 选 Driver）→ DefaultDriver.CreateClient：
  │    build(ctx, c, runtime)
  │    ├─ discovery 路径：Common.NewPickPool 调 runtime.DiscoveryResolver 与
  │    │    runtime.LoadBalance.Chain(resolver, service)；seed = 首个存活端点；msdsn.Parse(seed DSN)
  │    │    → mssql.NewConnectorConfig；Dialer 只承载本轮 connect 预算
  │    │    → sqlserver.New(Config{Conn: sql.OpenDB(connector)})
  │    │    → OpenEndpoint(addr)：拷贝 msdsn.Config、替换 Host/Port，新建 connector + sql.OpenDB
  │    │      （未设 tls.server-name 时按端点主机补 ServerName）
  │    └─ 直连路径：sqlserver.Open(DSN)
  │    gormcore.Open：gorm.Open → applyPoolSQL（连接池旋钮）→ observe 插件
  │       （db.system=microsoft.sql_server）+ resilience 回调（服务标签
  │       "gorm:sqlserver:<service-name|host>"）→ *DB bean，名为 <entry>
  ├─ ping 时启动探测：gormcore.StartupPing（HealthCheck → Ping，受 ping-timeout 约束）
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close)；health=true 时
  │    Provide health.Indicator "gorm:sqlserver:<name>"
  ├─ 运行；每个治理轮路由到被选中端点自己的池
  └─ SIGTERM → DB.Close(): 关 exec.Close（发现条目还有 txExec.Close）→ closers → 关闭所有端点池
```

### 2.2 Discovery 寻址 —— 每端点一个池

`database/sql` 自己决定一条语句用哪条物理连接，单池无法按轮遵守地址。设置
`service-name` 后，`build` 解析首个存活端点作为 SEED，在其上打开 gorm，并把
`OpenEndpoint(addr)` 交给 gormcore：拷贝 `msdsn.Config`、替换 `Host`/`Port`，经
`mssql.NewConnectorConfig` + `sql.OpenDB` 开池。治理 executor 每轮选 peer，路由
`gorm.ConnPool` 在该 peer 自己的 `*sql.DB` 上执行 —— 重试重新选点、端点重发布被跟随、
离开端点的池被回收。Connector 的 `Dialer` 不再选点，只承载本轮 connect 预算。

推论：设置 `service-name` 后配置的 `host`/`port` 永远不会被拨号 —— 发现臂先用种子端点
填好 host/port 再交给 `msdsn.Parse`，所以 examples/discovery/ 的 discovery 实例不配 host/port；
仍配了 `host` 会被忽略并告警。
mesh 模式下直接使用配置的 Host —— sidecar 负责 discovery+LB。

### 2.3 一次查询的逐层走读

`db.WithContext(ctx).Raw("SELECT @@VERSION").Scan(&v)`：

1. gormcore 的 `ApplyCallbacks` 已把 `gorm:raw` processor 替换为 resilience 回调。回调调用
   observe 插件的 `Plugin.Operation(tx, "raw")` 构造 `chain.Operation`（名称、
   `db.system=microsoft.sql_server`、`db.operation`、SQL 与访问 tag；插件在共享 statement
   的 dry-run session 上空跑方言 processor 取 SQL），并把它显式传给 `chain.Run`（不挂在
   ctx 上）。
2. `runtime.ExecutorFor` 组装的 executor 链运行该操作：治理的 timeout/retry/breaker，放火时
   含 fault 注入器；`gorm.ErrRecordNotFound` 视为成功。
3. 原 processor：路由 ConnPool 选中本轮端点池 → TDS 登录（encrypt 按 DSN，见 §3.2）
   → 查询。
4. executor 链最外层的 outbound observe 层发射信号：call span（db.system=microsoft.sql_server）、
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
| `user` | string | — | **必填**（expr `$ != ''`），查询转义后进 DSN userinfo。 | 空 → 绑定期 expr 失败。 |
| `password` | string | "" | 非必填（无 expr），查询转义后进 DSN userinfo。 | 认证失败（首次查询或启动探测）。 |
| `host` | string | "" | 无 `service-name` 时拨号它。⚠ `host`/`service-name` 二选一强制（绑定校验）。 | 两者皆空 → 实例快速失败 "one of host or service-name must be set"。 |
| `port` | string | 1433 | 字符串，拼在 `:` 后。 | 端口错 → 首次查询失败（或 `ping=true` 时启动探测在 `ping-timeout` 内失败）。 |
| `db` | string | — | **必填**（expr `$ != ''`），DSN 的 `database=` 参数。 | 空 → 绑定期 expr 失败。 |
| `dial-timeout` | duration | 0 | → DSN `dial+timeout=<秒>`（整数秒；亚秒值**向上取整**到 1s —— 截断成 0 等于"无超时"）。0 = 驱动默认。 负值在绑定期报错。 | 太小 → 高负载网络间歇性拨号超时。 |
| `connect-timeout` | duration | 0 | → DSN `connection+timeout=<秒>`（同样的取整规则）。0 = 驱动默认。SQL Server 无 DSN 级读写超时 —— 逐操作超时走 `WithContext` + governance。 负值在绑定期报错。 | 太小 → 负载下登录超时。 |

### 3.2 TLS 块（`tls.*`，共享 `security.TLSConfig`，映射到 DSN 参数）

映射目标是 **DSN 参数**，不是 `*tls.Config`。共享 security 块的 `cert-file`/`key-file` 在
DSN 里没有位置，设置它们会在配置绑定阶段报错（不会被静默忽略）：

| Key | 默认值 | 映射到 | 说明 |
|-----|--------|--------|------|
| `tls.enabled` | false | `encrypt=true` | 关闭时不发 `encrypt` 参数；应用 go-mssqldb 默认（见[其文档](https://github.com/microsoft/go-mssqldb#connection-parameters)）。 |
| `tls.insecure-skip-verify` | false | `TrustServerCertificate=true` | 仅在 `encrypt=true` 时发出（嵌套于 Enabled，config.go:88-90）。 |
| `tls.ca-file` | "" | `certificate=<URL 转义路径>` | PEM 服务器证书路径；`starter_test.go` 验证（`certificate=%2Fca.pem`）；不可读在 build 期 `msdsn.Parse` 失败。 |
| `tls.server-name` | "" | `hostNameInCertificate=<URL 转义名>` | 校验证书时使用的名字（即 `tls.Config.ServerName`）。未设时按端点主机（直连 `host` 或发现模式每端点的 host）；按 IP 拨号或解析地址与证书名不一致时显式设它。 |
`tls.cert-file`、`tls.key-file` 虽在共享块里，但 sqlserver DSN 表达不了，设置后绑定期报错（`Config.Validate`）。
mTLS 需要时用自定义 connector。

### 3.3 Discovery keys（来自 Common）

`service-name`（激活 resolver 拨号器）、`scheme`、`discovery`（backend bean 名）—— 见 gormcore 的逐 key 表。⚠ 设了 `service-name` 时，`host`/`port` 不参与 ——
发现臂用种子端点填充后再解析 DSN；仍配了 `host` 会被忽略并告警；`examples/discovery/` 因此不配 host/port。

---

## 4. 验证与故障演练

### 4.1 演练：TLS 握手失败（对明文/不受信服务器 encrypt）

1. 启动 compose 里的 SQL Server（其自签证书不被本机信任）。
2. 开启加密但不加信任：

```properties
spring.gorm.primary.tls.enabled=true
```

3. `go run .` → 首次查询报 TLS 信任错误（`ping=true` 时启动探测在 `ping-timeout` 内报错）
   （certificate signed by unknown authority）。
4. 补上信任（任一即可修复）：

```properties
spring.gorm.primary.tls.insecure-skip-verify=true   # 仅开发环境
# 或：tls.ca-file=/path/to/server-cert.pem
```

5. 再翻回 `tls.enabled=false` —— 明文 TDS 恢复。双向演练 encrypt 映射。

### 4.2 验证 discovery 寻址

`examples/discovery/` 的 `discovery` 实例不配 `host`/`port`（种子端点填充）；冒烟打印
`discovery: sqlserver resolved via backend -> version OK` 与
`discovery switch: endpoint republished ... gorm followed live`，证明实际拨号地址来自 backend，
且运行中重发布端点会被下一条语句跟随。接入真实 backend 后扩容服务，后续治理轮会落在
新端点（每轮 Pick 一次，并在该端点自己的池上执行）。

### 4.3 Resilience 热加载演练（examples/governance/）

示例用三个 `source.FileSource` 读 `conf/{timeoutretry,breaker,ratelimit}.properties`，
运行中改写规则文件验证 timeout/retry、熔断与限流热加载：

```bash
./check.sh                                   # 起 compose + 冒烟（自断言，打印 SMOKE OK）
# 或：cd examples/governance && docker compose up -d && go run .
```

冒烟先把慢查询（`WAITFOR DELAY '0:00:00.5'`）在 20ms 超时规则下打成
`ErrCallTimeout`/`DeadlineExceeded`，再用阈值 1 的熔断规则让下一次调用以
`ErrCircuitOpen` 快速失败，最后用 rate-limit=2 的规则打出一部分 `ErrRateLimited`；
每条规则都靠改写 `conf/*.properties` 生效，不用重启。

### 4.4 可观测（examples/observability/）

`examples/observability/` 引入 `starter-otel` + `starter-actuator`：配置
`spring.observability.trace.exporter=stdout`、`spring.observability.metrics.port=0`，
actuator 在 `127.0.0.1:9370` 暴露 `/metrics`。冒烟执行一次 Create 后自断言并打印
`observability OK: db metrics + pool stats ...`：`/metrics` 上有
`db_client_operation_duration_seconds_count{db_system="microsoft.sql_server",db_operation="create"}`，
stdout 有 `db.system=microsoft.sql_server` 的 span，输出里有 `_app_gorm_access` 访问日志。
`slow-threshold=200ms` 另外换入 gorm 慢查询 logger（经 go-spring.org/log 转发，TagAppDef，
消息体为纯文本）。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 启动失败："one of host or service-name must be set" | 两者皆空 | 设置其一（绑定校验）。 |
| 主机健康但启动探测超时（`ping=true`） | 服务器仍在初始化（mssql 镜像慢） | 以 compose 健康检查为准，别看端口开没开。 |
| 启动探测（`ping=true`）或首次查询报 TLS 信任错误 | `tls.enabled=true` 且无 `insecure-skip-verify`/`ca-file` | 补信任或关 encrypt（§4.1）。 |
| 期望 mTLS 但客户端从不出示证书 | `tls.cert-file`/`key-file` 在 DSN 里表达不了 | 需自定义 connector。 |
| discovery 端点证书主机名不匹配 | 端点主机名不在证书里（`tls.server-name` 未设时按端点主机校验） | 把 `tls.server-name` 设为证书里的名字（→ `hostNameInCertificate`）。 |
| discovery 实例连不上 | backend 标签不匹配（`discovery` key）或服务未注册 | 核对 bean 名与配置；resolver 错误启动期有日志。 |
| 负载下登录超时 | `connect-timeout` 太小 | 调大，或保持 0 用驱动默认。 |
| `key`/`value` 列 SQL 报错 | SQL Server 保留字 | 用 gorm tag 重映射（`column:kkey`），照 examples/basic/ 做。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 方言特有 key | 9 个 value tag（8 个连接 key + `tls` 块；块内 6 个 key，其中 cert-file/key-file 绑定期拒绝；共享 key 见 gormcore USAGE） |
| 必填 | 2（`user`、`db`，expr `$ != ''`）+ host 或 service-name |
| quickstart 外部依赖 | 1（SQL Server，docker） |
| 死绑定 key | 0（`tls.cert-file`/`key-file` 绑定期拒绝，不是静默死键） |
| "注意/坑" 条数 | 5 |

设计嫌疑：没有通往基于 `*tls.Config` 的 connector 的路径（mTLS）。"discovery 接管寻址时仍要求可解析的哑 host/port"已于 2026-12-17 关闭——
发现臂在解析 DSN 前已用种子端点填好 host/port，examples/discovery/ 因此不配 host/port。
