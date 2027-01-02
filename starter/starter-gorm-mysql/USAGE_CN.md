# starter-gorm-mysql 使用说明 — 参考手册

深度使用参考。概览见 [README_CN.md](README_CN.md)。锚定 [examples/basic/](examples/basic/)、
[examples/discovery/](examples/discovery/)、[examples/governance/](examples/governance/)、
[examples/observability/](examples/observability/)、[examples/load/](examples/load/) 与
[examples/driver/](examples/driver/)。**GORM 语义属于 [gorm 官方文档](https://gorm.io/docs/)；
MySQL DSN 参数语义属于 [go-sql-driver/mysql](https://github.com/go-sql-driver/mysql#dsn-data-source-name)**
——本文只写绑定面与 go-spring 的增量（装配、服务发现、TLS、可观测、健康检查）。

**激活条件**：`spring.gorm.<name>` 下每个条目对应一个 client bean（名为 `<name>`；对
`spring.gorm` 做 OnProperty 前缀检查）。条目的 `backend` 指名本方言；指向其他后端的条目由各自的
starter 认领。没有 `enabled` 开关——存在条目即激活；没有条目时完全不注册。共享部分
（wrapper 生命周期、连接池、observe 插件链、健康检查、实例级 Driver 装配，以及 `Common`
逐 key 表）见 [starter-gorm 的 USAGE](../starter-gorm/USAGE_CN.md)，此处不再重复。

---

## 1. 完整工程示例

一个贴近真实的服务：固定 addr 的 `primary` 实例 + 经 etcd 服务发现解析的 `cluster` 实例 +
actuator 健康检查 + OTel 可观测。目录结构：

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
    go-spring.org/spring               v1.3.4
    go-spring.org/starter-gorm-mysql   latest
    go-spring.org/starter-discovery-etcd latest   // etcd discovery 后端
    go-spring.org/starter-actuator     latest   // /health + /readyz
    go-spring.org/starter-otel         latest   // trace/metric 导出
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
    _ "go-spring.org/starter-discovery-etcd" // 注册 etcd discovery 后端
    _ "go-spring.org/starter-gorm-mysql"
)

func main() {
    gs.Provide(dao.NewService).As[gs.Rooter]()
    gs.Run()
}
```

**dao/dao.go** —— 两个实例按实例名注入：

```go
package dao

import (
    "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-mysql"
)

type Service struct {
    Primary *gormcore.DB `autowire:"primary"` // 固定 addr，带连接池调优
    Cluster *gormcore.DB `autowire:"cluster"` // 走服务发现（etcd）
}

func NewService() *Service { return &Service{} }

func (s *Service) Init() error { // gs InitMethod：建表 + 两条链路冒烟
    if err := s.Primary.AutoMigrate(&KV{}); err != nil {
        return err
    }
    return s.Cluster.Exec("SELECT 1").Error
}
```

**conf/app.properties** —— 完整带注释的配置面：

```properties
# --- primary：固定 addr ---------------------------------------------------------
spring.gorm.primary.backend=mysql
spring.gorm.primary.user=root
spring.gorm.primary.password=123456
spring.gorm.primary.addr=127.0.0.1:3306
spring.gorm.primary.db=test
spring.gorm.primary.parse-time=true          # DATETIME 扫描为 time.Time
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.slow-threshold=200ms

# --- cluster：服务发现解析（etcd）----------------------------------------------
spring.gorm.cluster.backend=mysql
spring.gorm.cluster.user=root
spring.gorm.cluster.password=123456
spring.gorm.cluster.db=test
spring.gorm.cluster.service-name=mysql-cluster
spring.gorm.cluster.discovery=main    # -> ${spring.discovery.main} 块的后端 bean
spring.gorm.cluster.conn-max-lifetime=30m  # 仅连接池卫生；端点切换按轮生效（见 §4.3）

# --- etcd 注册中心（注册与发现共用）---------------------------------------------
spring.discovery.main.backend=etcd
spring.discovery.main.endpoints=127.0.0.1:2379

# --- actuator（聚合 gorm:mysql:<name> 指示器）-----------------------------------
spring.actuator.addr=:9370

# --- 可观测 ---------------------------------------------------------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=9464
```

**拉起外部依赖**：

```bash
docker run -d --name mysql -p 127.0.0.1:3306:3306 \
  -e MYSQL_ROOT_PASSWORD=123456 -e MYSQL_DATABASE=test mysql:8
docker run -d --name etcd -p 127.0.0.1:2379:2379 \
  quay.io/coreos/etcd:v3.5.17 etcd --listen-client-urls http://0.0.0.0:2379 \
  --advertise-client-urls http://127.0.0.1:2379
# Jaeger all-in-one（可选）：
docker run -d --name jaeger -p 127.0.0.1:16686:16686 -p 127.0.0.1:4317:4317 jaegertracing/all-in-one:1.76.0
# 向 etcd 注册两个 MySQL 实例（registrar 的 key/value 布局）：
ETCDCTL_API=3 etcdctl put /services/mysql-cluster/a \
  '{"service_name":"mysql-cluster","addr":"127.0.0.1:3306"}'
go run .
```

**验证**：

```bash
curl -i 127.0.0.1:9370/readyz                 # UP：gorm:mysql:primary + gorm:mysql:cluster
curl -i 127.0.0.1:9370/health                 # 聚合指示器
curl -s 127.0.0.1:9464/metrics | grep db_client_operation_duration
curl -s '127.0.0.1:16686/api/traces?service=demo&limit=1' | grep '"data":\['
```

---

## 2. 装配与时序

```
import starter-gorm-mysql
  └─ init: gs.Module(gs.OnProperty("spring.gorm"), ...)   —— 注册在 starter.go
gs.Run()
  ├─ OnProperty("spring.gorm") 命中；conf.BindByBackend 绑定 backend 指向本方言的条目，为每个 <name> 绑定一份 Config，
  │    并调用 Config.Validate（addr 或 service-name 必须设其一）
  ├─ 每实例：newClient（注入 *outbound.Runtime；按 ${driver} 选 Driver）→ DefaultDriver.CreateClient：
  │    build(ctx, c, runtime)
  │    ├─ TLS：c.TLS.BuildClient() -> *tls.Config；mysql.RegisterTLSConfig("gstls_<n>", cfg)
  │    ├─ DSN(): user:pass@tcp(addr)/db?params
  │    └─ 服务发现（设了 service-name 且 mesh 关闭）：Common.NewPickPool 调 runtime.DiscoveryResolver
  │         与 runtime.LoadBalance.Chain(resolver, service) 构建受治理的链 + resolver，
  │         取首个存活端点作为 SEED，在其上打开 gorm，并把 OpenEndpoint(addr) 交给 gormcore
  │         （每个端点一个 mysql.NewConnector + sql.OpenDB）
  │    gormcore.Open：在 seed 上 gorm.Open -> applyPoolSQL（每个端点池同样套用）
  │       -> observe 插件（db.system=mysql）
  │       -> 治理：服务标签 "gorm:mysql:<service-name|addr>" 的 resilience/fault executor 回调
  │       -> *DB
  ├─ ping 时启动探测：gormcore.StartupPing（HealthCheck → Ping，受 ping-timeout 约束）
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close)
  ├─ health=true 时健康指示器 "gorm:mysql:<name>" 以 health.Indicator 导出
  └─ DB.Close（SIGTERM）：关 exec.Close（发现条目还有 txExec.Close）-> 注销 TLS -> 关闭所有端点池
```

**一次查询逐层走读**（引入 starter-otel）：
`db.WithContext(ctx).Exec("SELECT 1")` → resilience 回调包裹 `gorm:raw` processor 时调用 observe
插件的 `Plugin.Operation(tx, "raw")` 构造 `chain.Operation`（名称、`db.system=mysql`、`db.operation`、
SQL 与访问 tag；插件在共享 statement 的 dry-run session 上空跑方言 processor 取 SQL），并把它
显式传给 `chain.Run`（不挂在 ctx 上）→ `runtime.ExecutorFor` 组装的 executor 链运行：最外层的
outbound observe 层发射信号（call span（`db.system=mysql`）、call 级
`db.client.operation.duration`、attempt 级 `db.client.attempt.duration`、
`db.client.active_requests`，以及那一条访问日志：错误 → Warn，无 SQL 的成功 → Info，带 SQL 的
成功 → Debug）→ 路由 ConnPool 读取本轮选中的 peer，并从**该端点自己的** `*sql.DB` 取连接
（重试重新选点，可能落到另一个端点的池）→ 驱动执行。

**为什么每个端点一个池**：`database/sql` 自己决定一条语句用哪条物理连接，单池无法按轮遵守
地址。因此 starter 为每个发现的 `host:port` 各开一个 `*sql.DB`（用解析好的 seed DSN、替换
`Addr` 后经 `mysql.NewConnector` + `sql.OpenDB` 构造），并把语句路由到被选中端点的池。seed 是
gorm 打开时用的端点，治理轮之外的调用（如预热）用它。`PrepareStmt` 与该路由不兼容——缓存的
`*sql.Stmt` 绑在 prepare 时的端点上。

---

## 3. 逐 key 行为参考

`spring.gorm.<name>.*` 下的 MySQL 专有 key（共享 key 见
[starter-gorm USAGE §3](../starter-gorm/USAGE_CN.md) 的逐 key 表）：

| Key | 类型 | 默认 | 行为 / 联动 | 配错后果 |
|-----|------|------|------------|----------|
| `driver` | string | `""` | 按 bean 名选择 `Driver`；空 = 容器中的默认 `DefaultDriver`。 | 指定不存在的 bean → 构造失败。 |
| `user` | string | — | DSN user 段。**必填**（expr `$ != ''`）。 | 空 → 绑定期 expr 失败。 |
| `password` | string | "" | DSN password 段。非必填（无 expr），不做 URL 转义（go-sql-driver 要求对 `:` `/` 等做百分号转义——需自行处理）。 | 认证失败；含特殊字符的密码未转义会破坏解析。 |
| `db` | string | — | 库名。**必填**（expr `$ != ''`）。 | 空 → 绑定期 expr 失败。 |
| `addr` | string | — | `tcp(...)` 里的 host:port。未设 `service-name` 时**必填**。⚠ 发现模式下 `addr` 被发现的 seed 端点替换（配了会告警）。 | 两者都不设 → 绑定校验报 `one of addr or service-name must be set`。 |
| `net` | string | "" | DSN network 词；空值渲染为 `tcp`。⚠ 发现模式下强制 `tcp`（seed DSN 按端点重建）。除 tcp 外只有 `unix` 有意义（addr=socket 路径）。 | 设 `net=udp` 等 → 驱动拨号错误。 |
| `timeout` | duration | 0 | DSN `timeout=`（拨号+认证上限），`time.Duration.String()` 格式。 | 0 = 驱动默认（依赖 OS）；太小 → 间歇拨号失败。 |
| `read-timeout` / `write-timeout` | duration | 0 | DSN `readTimeout=` / `writeTimeout=`。 | readTimeout 小于最慢合法查询 → 读中途 `invalid connection`。 |
| `charset` | string | "" | DSN `charset=`。 | 空 = 服务端默认（老服务端常 latin1）→ 乱码。 |
| `parse-time` | bool | **false** | 仅在设置时输出 `parseTime=true`。⚠ 经典坑：默认 false 时把 `DATETIME`/`TIMESTAMP` 列扫进 `time.Time` 会失败（`unsupported Scan`）；带时间字段的 gorm 模型必须 `parseTime=true`。 | 所有时间列运行期扫描报错。 |
| `loc` | string | "" | DSN `loc=`，做 QueryEscape（`Asia/Shanghai` → `Asia%2FShanghai`）。仅在 `parseTime=true` 时有意义。 | 不设 = UTC；时区列出现意外偏移。 |
| `tls.*` | block | off | 6 个共享 `security` key（`tls.enabled`、`tls.ca-file`、`tls.cert-file`、`tls.key-file`、`tls.server-name`、`tls.insecure-skip-verify`）。启用时向驱动注册名为 `gstls_<n>` 的 `*tls.Config`，DSN 写 `tls=gstls_<n>`。⚠ DSN 内建短名 `tls=true`/`skip-verify`/`preferred` **无法**通过配置触达——starter 一律用自注册配置。`ca-file` 留空回退系统根证书。发现模式下 `tls.server-name` 未设时每个端点按自己的 host 校验证书。 | `ca-file` 不可读会在 build 期失败（fail-fast）。`server-name` 未设且 addr 是 IP → 校验模式下证书主机名不匹配。 |

方言侧 ⚠ 耦合：`parse-time`+`loc` 成对出现；`service-name` 下 `addr`+`net` 均为死 key；
`tls.enabled=true` 时引用的证书文件在构造期（build）读取，缺失/损坏即失败。

配置核对（本 starter 的 value tag）：`driver`、`user`、`password`、`net`、`addr`、`db`、`timeout`、
`read-timeout`、`write-timeout`、`charset`、`parse-time`、`loc`、`tls`——与上表一一对应，无多余项。

---

## 4. 验证与故障演练

### 4.1 基线

```bash
curl -i 127.0.0.1:9370/readyz                       # 两个 gorm:mysql:* 指示器均 UP
curl -s 127.0.0.1:9464/metrics | grep db_client_operation_duration   # 每操作直方图
```

### 4.2 TLS

```properties
spring.gorm.primary.tls.enabled=true
spring.gorm.primary.tls.ca-file=/path/ca.pem
# 可选：mTLS、按 IP/发现模式校验证书名
# spring.gorm.primary.tls.cert-file=/path/client-cert.pem
# spring.gorm.primary.tls.key-file=/path/client-key.pem
# spring.gorm.primary.tls.server-name=mysql.internal
```

把 `tls.*` 指向真实证书并重启；`build` 里的启动日志
`creating gorm mysql client, addr=... ` 会先出现——CA 文件损坏在任何拨号**之前**失败。
服务端验证协商：TLS 会话的 `SHOW STATUS LIKE 'Ssl_cipher'` 非空。

### 4.3 服务发现故障切换演练（摘除一个端点）

1. 注册两个实例（第二个指向另一台 MySQL，或同机不同 key）：

```bash
ETCDCTL_API=3 etcdctl put /services/mysql-cluster/a '{"service_name":"mysql-cluster","addr":"127.0.0.1:3306"}'
ETCDCTL_API=3 etcdctl put /services/mysql-cluster/b '{"service_name":"mysql-cluster","addr":"127.0.0.1:3307"}'
```

2. 启动应用；两个 key 都进入 resolver 端点集；每个治理轮二选一，并在该端点自己的池上执行。
3. 摘除一个端点：

```bash
ETCDCTL_API=3 etcdctl del /services/mysql-cluster/b
```

4. watch 推送新快照；下一轮只选到 `a`，`b` 的池在离开快照后被回收。已在 `b` 上执行的
   语句会跑完，其余不会再路由到它。
5. 观察火焰：`docker stop` 被删 key 背后的 MySQL——新拨号命中幸存者（查询继续 200）、
   `db.client.operation.duration` 继续记录、watch 稳定后访问日志不再出现新的拨号错误。

### 4.4 parseTime 演练

去掉 `parseTime=true`，跑一个含 `time.Time` 字段的模型 → 该列每次扫描报
`unsupported Scan, storing driver.Value type []uint8 into type *time.Time`。恢复该 key。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 绑定校验报 `one of addr or service-name must be set` | 两个 key 都没配 | 设 `addr` 或 `service-name`。 |
| 启动失败含 `startup ping failed`（外层 `failed to create gorm client`） | addr/凭据错误，或 `ping-timeout` 内 DB 不可达 | 修配置或调大 `ping-timeout`；这是 fail-fast ping，不是运行期故障。 |
| `unsupported Scan ... []uint8 ... time.Time` | `parse-time` 默认 false | 设 `parseTime=true`（需要时加 `loc`）。 |
| 发现型 client 拨的是配置 `addr` 而非注册中心端点 | 未设 `service-name`——走了直连路径 | 设 `service-name`（把 `discovery` 设为 discovery bean 名，即 `spring.discovery` 下的实例名）。 |
| 发现拨号报 `no endpoints` / 端点集为空 | 实例名不匹配或无存活 key | 检查 `discovery` key 引用的是已设 `backend` 的 `spring.discovery.<name>` 条目（如 `main`）；检查前缀下 etcd key。 |
| 时间值差了几个小时 | `parseTime=true` 但 `loc` 未设（默认 UTC） | 设 `loc=Asia/Shanghai`（或你的时区）。 |
| 慢查询中途连接断开 | `read-timeout` 小于查询耗时 | 调大 `read-timeout` 或优化查询。 |
| 每查询无 db.* span/指标/访问日志 | 未引入 starter-otel | 引入 starter-otel；observe 插件始终安装，provider 就绪时每个操作都会声明自己的身份。 |
| 本地 TLS 正常、生产报主机名不匹配 | `tls.server-name` 未设且 addr 是 IP | 把 `tls.server-name` 设为证书 CN。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 方言特有 key | 13 个 value tag（12 个连接 key + `tls` 块；块内 6 个 key；共享 key 见 gormcore USAGE） |
| 其中必填 | 2（`user`/`db`，expr `$ != ''`）+ `addr`/`service-name` 二选一 |
| quickstart 前置外部依赖 | 1（MySQL；发现另需 etcd，trace 另需 Jaeger） |
| "注意/坑"条数 | 6（parseTime、password 转义、tls 短名不可达、发现模式死 addr/net、ping 不校验 db、loc 耦合） |

设计嫌疑：`password` 非必填（空串对应无密码认证）；驱动的内建
`tls=true`/`skip-verify` 模式不经完整 security 块无法使用；`parseTime=false` 默认值与
"带时间字段的 gorm 模型"这一常见设定相悖。
