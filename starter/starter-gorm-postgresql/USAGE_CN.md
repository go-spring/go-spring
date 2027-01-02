# starter-gorm-postgresql 使用说明 — 参考手册

深度使用参考。概览见 [README_CN.md](README_CN.md)。锚定 [examples/basic/](examples/basic/)、
[examples/discovery/](examples/discovery/)、[examples/governance/](examples/governance/)、
[examples/observability/](examples/observability/)、[examples/load/](examples/load/) 与
[examples/driver/](examples/driver/)。**GORM 语义属于 [gorm 官方文档](https://gorm.io/docs/)；
PostgreSQL 连接串语义属于 [pgx](https://github.com/jackc/pgx/blob/master/connstring.go)
（libpq 兼容，含 `sslmode`）**——本文只写绑定面与 go-spring 的增量（装配、服务发现、TLS、可观测、健康检查）。

**激活条件**：`spring.gorm.<name>` 下每个条目对应一个 client bean（名为 `<name>`；对
`spring.gorm` 做 OnProperty 前缀检查）。条目的 `backend` 指名本方言；指向其他后端的条目由各自的
starter 认领。没有 `enabled` 开关。共享部分（wrapper 生命周期、
连接池、observe 插件链、健康检查、实例级 Driver 装配，以及 `Common` 逐 key 表）见
[starter-gorm 的 USAGE](../starter-gorm/USAGE_CN.md)，此处不再重复。

---

## 1. 完整工程示例

固定 host 的 `primary` 实例 + actuator 健康检查 + OTel 可观测。目录结构：

```
demo/
├── go.mod
├── main.go
├── dao/
│   └── dao.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖）：

```
module demo

go 1.27

require (
    go-spring.org/spring                 v1.3.4
    go-spring.org/starter-gorm-postgresql  latest
    go-spring.org/starter-actuator       latest   // /health + /readyz
    go-spring.org/starter-otel           latest   // trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "demo/dao"

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-gorm-postgresql"
)

func main() {
    gs.Provide(dao.NewService).As[gs.Rooter]()
    gs.Run()
}
```

**dao/dao.go** —— 按实例名注入：

```go
package dao

import (
    "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-postgresql"
)

type Service struct {
    DB *gormcore.DB `autowire:"primary"`
}

func NewService() *Service { return &Service{} }

func (s *Service) Init() error { // gs InitMethod：建表 + 冒烟查询
    if err := s.DB.AutoMigrate(&KV{}); err != nil {
        return err
    }
    return s.DB.Exec("SELECT 1").Error
}
```

**conf/app.properties** —— 完整带注释的配置面：

```properties
# --- primary：固定 host ---------------------------------------------------------
spring.gorm.primary.backend=postgresql
spring.gorm.primary.host=127.0.0.1
spring.gorm.primary.port=5432
spring.gorm.primary.user=postgres
spring.gorm.primary.password=123456
spring.gorm.primary.db=test
spring.gorm.primary.sslmode=disable      # 冒烟库为明文
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.slow-threshold=200ms
# TLS 走 sslmode + 证书文件（注释态；见 §3）：
# spring.gorm.primary.sslmode=verify-full
# spring.gorm.primary.sslrootcert=/path/ca.pem
# spring.gorm.primary.sslcert=/path/client-cert.pem
# spring.gorm.primary.sslkey=/path/client-key.pem
# 或改用与 mysql 对称的 tls.* 块（证书只走一套键，且 sslmode 不能是 disable）：
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.ca-file=/path/ca.pem

# --- actuator（聚合 gorm:postgresql:<name> 指示器）--------------------------------
spring.actuator.addr=:9370

# --- 可观测 ---------------------------------------------------------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=9464
```

**拉起并验证**：

```bash
docker run -d --name postgres -p 127.0.0.1:5432:5432 \
  -e POSTGRES_PASSWORD=123456 -e POSTGRES_DB=test postgres:16
# Jaeger all-in-one（可选）：
docker run -d --name jaeger -p 127.0.0.1:16686:16686 -p 127.0.0.1:4317:4317 jaegertracing/all-in-one:1.76.0
go run .

curl -i 127.0.0.1:9370/readyz                 # UP：gorm:postgresql:primary
curl -i 127.0.0.1:9370/health
curl -s 127.0.0.1:9464/metrics | grep db_client_operation_duration
curl -s '127.0.0.1:16686/api/traces?service=demo&limit=1' | grep '"data":\['
```

---

## 2. 装配与时序

```
import starter-gorm-postgresql
  └─ init: gs.Module(gs.OnProperty("spring.gorm"), ...)   —— 注册在 starter.go
gs.Run()
  ├─ OnProperty("spring.gorm") 命中；conf.BindByBackend 绑定 backend 指向本方言的条目，为每个 <name> 绑定一份 Config，
  │    并调用 Config.Validate（host 或 service-name 必须设其一；tls.enabled 与 sslmode=disable 冲突；
  │    tls.* 证书键不得与 sslrootcert/sslcert/sslkey 同设）
  ├─ 每实例：newClient（注入 *outbound.Runtime；按 ${driver} 选 Driver）→ DefaultDriver.CreateClient：
  │    build(ctx, c, runtime)
  │    ├─ DSN(): "host=.. port=.. user=.. password=.. dbname=.. sslmode=.."（+ 可选段）
  │    ├─ 服务发现（设了 service-name 且 mesh 关闭）：Common.NewPickPool 调 runtime.DiscoveryResolver
  │    │    与 runtime.LoadBalance.Chain(resolver, service) 构建受治理的链 + resolver，
  │    │    取首个存活端点作为 SEED，用种子 host/port 填 DSN（配置的 host/port 被替换）
  │    ├─ pgx.ParseConfig(DSN)：校验 DSN/端口并读取 sslrootcert/sslcert/sslkey（若设）
  │    ├─ tls.enabled=true 时：c.TLS.BuildClient() 得到 *tls.Config，并合并进 pgxCfg.TLSConfig
  │    │    （只覆盖 tls 块实际配置的字段：RootCAs/Certificates/InsecureSkipVerify/ServerName；
  │    │     ServerName 未设时按端点主机：直连为 host，发现模式每端点按自己的 host）
  │    └─ 发现模式：OpenEndpoint(addr) 拷贝 pgxCfg、替换 Host/Port（必要时逐端点补 ServerName）
  │         并交 stdlib.OpenDB；DialFunc 只承载本轮 connect 预算
  │    gormcore.Open：在 seed 上 gorm.Open -> applyPoolSQL（连接池旋钮）
  │       -> observe 插件（db.system=postgresql）
  │       -> 治理：服务标签 "gorm:postgresql:<service-name|host>" 的 resilience/fault executor 回调
  │       -> *DB
  ├─ ping 时启动探测：gormcore.StartupPing（HealthCheck → Ping，受 ping-timeout 约束）
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close)
  ├─ health=true 时健康指示器 "gorm:postgresql:<name>" 以 health.Indicator 导出
  └─ DB.Close（SIGTERM）：关 exec.Close（发现条目还有 txExec.Close）-> 关闭所有端点池
```

**一次查询逐层走读**（引入 starter-otel）：
`db.WithContext(ctx).Exec("SELECT 1")` → resilience 回调包裹 `gorm:raw` processor 时调用 observe
插件的 `Plugin.Operation(tx, "raw")` 构造 `chain.Operation`（名称、`db.system=postgresql`、
`db.operation`、SQL 与访问 tag；插件在共享 statement 的 dry-run session 上空跑方言 processor
取 SQL），并把它显式传给 `chain.Run`（不挂在 ctx 上）→ `runtime.ExecutorFor` 组装的 executor 链
运行：最外层的 outbound observe 层发射信号（call span（`db.system=postgresql`）、call 级
`db.client.operation.duration`、attempt 级 `db.client.attempt.duration`、
`db.client.active_requests`，以及那一条访问日志：错误 → Warn，无 SQL 的成功 → Info，带 SQL 的
成功 → Debug）→ 路由 ConnPool 读取本轮选中的 peer，并从**该端点自己的** `*sql.DB` 取连接
（重试重新选点，可能落到另一个端点池）→ pgx 执行。

**为什么每个端点一个池**：`database/sql` 自己决定一条语句用哪条物理连接，单池无法按轮遵守
地址。starter 只解析一次 pgx 配置（在 seed 端点 DSN 上），然后为每个发现的 `host:port` 用
替换了 `Host`/`Port` 的配置拷贝各开一个 `*sql.DB`（`stdlib.OpenDB`）。发现模式下配置的
`host`/`port` 被 seed 替换，不必是真实地址；gorm 在 seed 上打开时构造期不连库（自动 ping 已关闭，也不跑版本探测），所以只有查询真的回退到 seed 池时才需要它可达。

---

## 3. 逐 key 行为参考

`spring.gorm.<name>.*` 下的 PostgreSQL 专有 key（共享 key 见
[starter-gorm USAGE §3](../starter-gorm/USAGE_CN.md) 的逐 key 表）：

| Key | 类型 | 默认 | 行为 / 联动 | 配错后果 |
|-----|------|------|------------|----------|
| `driver` | string | `""` | 按 bean 名选择 `Driver`；空 = 容器中的默认 `DefaultDriver`。 | 指定不存在的 bean → 构造失败。 |
| `host` | string | — | DSN `host=`。未设 `service-name` 时**必填**。⚠ 发现模式下被发现的 seed 端点替换（配了会告警）。 | 两者都不设 → 绑定校验报 `one of host or service-name must be set`。 |
| `port` | string | `5432` | DSN `port=`。⚠ 发现模式下被 seed 端点的端口替换。 | 直连时非数字端口让 build 失败。 |
| `user` | string | — | DSN `user=`。**必填**（expr `$ != ''`）。 | 空 → 绑定期 expr 失败。 |
| `password` | string | "" | DSN `password=`。非必填（无 expr）。含空白、引号或反斜杠的值会加引号并转义。 | 认证失败（首次查询，或 `ping=true` 时启动探测）。 |
| `db` | string | — | DSN `dbname=`。**必填**（expr `$ != ''`）。 | 空 → 绑定期 expr 失败。 |
| `sslmode` | string | `disable` | DSN `sslmode=`——是否协商 TLS 的开关（libpq 取值：`disable`/`allow`/`prefer`/`require`/`verify-ca`/`verify-full`；语义见 [pgx/libpq 文档](https://www.postgresql.org/docs/current/libpq-connect.html#LIBPQ-CONNECT-SSLMODE)）。`tls.enabled=true` 时向 pgx 合并 `*tls.Config`，但 `sslmode` 仍决定是否协商，且 `sslmode=disable` 被绑定期校验拒绝。 | 对仅 TLS 的服务端留着 `disable` → 连接被拒；`sslmode=require` 且未配根证书（也未配 `tls.ca-file`）→ 不校验服务端证书；`tls.enabled` + `sslmode=disable` → 绑定期报错。 |
| `sslrootcert` | string | "" | DSN `sslrootcert=`（PEM CA 路径）。对 `verify-ca`/`verify-full` 有意义。⚠ 与 `tls.ca-file` 同设时冲突（绑定期拒绝，与 `tls.enabled` 无关）。 | 路径不可读 → build 期 `pgx.ParseConfig` 失败。 |
| `sslcert` / `sslkey` | string | "" | DSN `sslcert=` / `sslkey=`（客户端证书对），用于 mTLS 认证。⚠ `sslmode=disable` 时设置了也无效果；与 `tls.cert-file`/`tls.key-file` 同设时冲突（绑定期拒绝，与 `tls.enabled` 无关）。 | 只设证书对不升 sslmode → 静默明文；路径不可读/只设一半 → build 期失败。 |
| `timezone` | string | "" | DSN `TimeZone=`（字面大写 T 参数，gorm postgres 驱动的约定）。设置会话时区。 | 不设 = 服务端默认。 |
| `connect-timeout` | duration | 0 | DSN `connect_timeout=`，取整**秒**（**向上取整**：500ms → 1、2500ms → 3）。 | 0 = 不设上限（OS 默认）。 |
| `tls.*` | block | off | 6 个共享 `security` key（`enabled`/`ca-file`/`cert-file`/`key-file`/`server-name`/`insecure-skip-verify`）。启用时 `BuildClient()` 的结果**合并**进 pgx 按 `sslmode` 解析出的 `*tls.Config`：只覆盖实际设置的字段（CA→`RootCAs`、证书对→`Certificates`、`insecure-skip-verify`、`server-name`），保留 pgx 从 `sslmode` 推导的校验设置。未设 `tls.server-name` 时按端点主机补上（直连为 `host`，发现模式每端点按自己的 host）。⚠ 不能与 `sslrootcert`/`sslcert`/`sslkey` 同用，且 `sslmode` 不能是 `disable`。 | `tls.enabled=true` + `sslmode=disable` → 绑定期报错；`tls.*` 证书键与 `ssl*` 证书键同设（与 `tls.enabled` 无关）→ 绑定期报错；`ca-file` 不可读 → build 期失败。 |

方言侧 ⚠ 耦合：`sslmode` 门控 `sslrootcert`/`sslcert`/`sslkey`（若用 `tls.*` 则改用其证书键）；
`tls.enabled` + `sslmode=disable`、以及 `tls.*` 证书键与 `ssl*` 证书键同设 → 绑定期报错；发现模式废掉
`host`/`port` 的拨号（被 seed 端点替换）。

配置核对（本 starter 的 value tag）：`driver`、`host`、`port`、`user`、`password`、`db`、`sslmode`、
`timezone`、`connect-timeout`、`sslrootcert`、`sslcert`、`sslkey`、`tls`——与上表一一对应，无多余项。

---

## 4. 验证与故障演练

### 4.1 基线

```bash
curl -i 127.0.0.1:9370/readyz                       # gorm:postgresql:primary 指示器 UP
curl -s 127.0.0.1:9464/metrics | grep db_client_operation_duration
```

### 4.2 TLS 演练

两种写法二选一（证书只走一套键）：

```properties
# 路径 A：sslmode + ssl* 证书键
spring.gorm.primary.sslmode=verify-full
spring.gorm.primary.sslrootcert=/path/ca.pem

# 路径 B：与 mysql 对称的 tls.* 块（sslmode 不能是 disable，且不得同时设 sslrootcert/sslcert/sslkey）
# spring.gorm.primary.sslmode=verify-full
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.ca-file=/path/ca.pem
```

1. 选择一种写法并重启；`ping=true` 时协商失败会在启动探测（`ping-timeout` 上限）处 fail-fast，
   默认 `ping=false` 时在首次查询失败。`tls.enabled=true` 同时设 `sslmode=disable`，或 `tls.*`
   证书键与 `sslrootcert`/`sslcert`/`sslkey` 同设（无论 `tls.enabled`），都会在绑定期报错。
2. 服务端验证：`SELECT ssl, version FROM pg_stat_ssl WHERE pid = pg_backend_pid();`
   返回 `ssl | TLSv1.3`。
3. 反向检查：对仅 TLS 的服务端把 `sslmode=disable` → 启动探测（`ping=true`）或首次查询报连接错误。

### 4.3 配错库演练

去掉 `db` → 绑定期 expr `$ != ''` 失败；写错成非空库名则应用照常启动——默认 `ping=false`
时构造期不连库——随后首次查询（如 `Init` 里的 `AutoMigrate`）报 `database "x" does not exist`。

### 4.4 服务发现故障切换（要点）

复刻 mysql starter 的演练（其 USAGE §4.3）：加一个 `service-name=postgres-cluster` 的实例 +
etcd discovery 后端；注册 `/services/postgres-cluster/<id>` key，值为
`{"service_name":"postgres-cluster","addr":"host:5432"}`；`etcdctl del` 删掉一个 key → watch
推送新快照 → 下一轮选到幸存者并在其池上执行，离开端点的池被路由层回收。演练中用
`SELECT inet_server_addr()` 区分落到哪台服务端。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 绑定校验报 `one of host or service-name must be set` | 两个 key 都没配 | 设 `host` 或 `service-name`。 |
| 绑定期报错 `tls.enabled=true conflicts with ...` | `tls.enabled=true` 且 `sslmode=disable`，或同时设了 `sslrootcert`/`sslcert`/`sslkey` | 二选一：改 `sslmode`，或只保留一套证书键。 |
| 绑定期报错 `tls certificate keys (...) conflict with sslrootcert/...` | `tls.ca-file/cert-file/key-file` 与 `ssl*` 证书键同时配置（即使 `tls.enabled=false`） | 只保留一套证书键。 |
| 启动失败含 `startup ping failed`（外层 `failed to create gorm client`） | host/凭据错误、服务端未起或 TLS 姿态不匹配 | 修配置；对照服务端检查 `sslmode`；`ping-timeout` 只决定等多久。 |
| 服务端要求 TLS，连接被拒 | 默认 `sslmode=disable` | 设 `sslmode=require`（或校验模式 + `sslrootcert`，或 `tls.*` 块）。 |
| 设了 `sslcert`/`sslkey` 但连接仍是明文 | `sslmode` 还是 `disable`——模式不要求时这些 key 是死的 | 提升 `sslmode`。 |
| 启动正常，首次查询报 `database ... does not exist` | `db` 写错（缺失会在绑定期 expr 失败）——ping 不碰库 | 正确设置 `db`。 |
| 发现型 client 拨的是配置 `host` | 未设 `service-name`——走了直连路径 | 设 `service-name`（把 `discovery` 设为后端 bean 名）。 |
| 每查询无 db.* span/指标/访问日志 | 缺 starter-otel | 引入 starter-otel；observe 插件始终安装，provider 就绪时每个操作都会声明自己的身份。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 方言特有 key | 13 个 value tag（12 个连接 key + `tls` 块；块内 6 个 key；共享 key 见 gormcore USAGE） |
| 其中必填 | 2（`user`/`db`，expr `$ != ''`）+ `host`/`service-name` 二选一 |
| quickstart 前置外部依赖 | 1（PostgreSQL；trace 另需 Jaeger） |
| "注意/坑"条数 | 5（tls/sslmode 冲突守卫、sslmode 门控、tls 与 ssl* 证书键二选一、ping 不校验 db、connect_timeout 取整） |

设计嫌疑：`password` 非必填（空串对应无密码认证）；TLS 有两套证书键（`sslrootcert`/`sslcert`/
`sslkey` 与 `tls.*`），两套证书键混配在绑定期拒绝（与 `tls.enabled` 无关），`sslmode` 与 `tls.enabled` 仍需人工配对。
`connect-timeout` 亚秒值向上取整，含空白的 DSN 值会加引号。
