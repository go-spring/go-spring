# starter-gorm-sqlite 使用说明（参考手册）

详细使用文档。概览见 [README_CN.md](README_CN.md)。所有行为声明均已对照源码
（`starter.go`、`config.go`）与可运行的 [examples/basic/](examples/basic/)（冒烟脚本
`examples/basic/check.sh`，无需 docker）核实。**SQLite 与 GORM 语义以官方文档为准** —
驱动：[glebarez/sqlite](https://github.com/glebarez/sqlite)（纯 Go，基于
[modernc.org/sqlite](https://gitlab.com/cznic/sqlite)，无 cgo）；ORM：[gorm.io](https://gorm.io/docs/)。
共享的 wrapper 生命周期、连接池/observe/health 接线与实例级 Driver 装配见
[gormcore](../starter-gorm/USAGE_CN.md)，此处不再重复。

**激活条件**：`backend=sqlite` 的 `spring.gorm` 条目注册一个名为 `<条目名>` 的
`*gormcore.DB` bean（外加配对的 `health.Indicator`）。指向其他后端的条目由各自的 starter 认领。没有条目时 starter 不注册任何东西，应用正常启动（`starter_test.go:TestSqliteNotTriggered`）。SQLite 是进程内数据库：**本方言
没有 TLS 配置块，也没有服务发现通道**（共享 Common 的 discovery keys 已刻意不再绑定 —— 见 §3.2）。

---

## 1. 完整工程示例

一个把小型 KV 存进文件型 SQLite 数据库的服务，外加一个内存实例用于测试。文件树
（与 [examples/basic/](examples/basic/) 同构）：

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
└── check.sh        # 复制 examples/basic/check.sh
```

**go.mod**（关键依赖）：

```
require (
    go-spring.org/spring          v1.3.x
    go-spring.org/starter-gorm-sqlite latest
    gorm.io/gorm                  v1.31.x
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
    _ "go-spring.org/starter-gorm-sqlite"
    "gorm.io/gorm"
)

type Service struct {
    DB *gormcore.DB `autowire:"primary"` // conf 里的 "primary" 实例
}

func main() {
    gs.Provide(&Service{}).As[gs.Rooter]()
    smoke.Run(runTest)
}

type greeting struct {
    ID      uint   `gorm:"primaryKey"`
    Message string `gorm:"size:255"`
}

func runTest(ctx context.Context, ts *struct {
    Service *Service `autowire:""`
}) {
    s := ts.Service
    var version string
    if err := s.DB.WithContext(ctx).Raw("SELECT sqlite_version()").Scan(&version).Error; err != nil {
        smoke.Fail("VERSION failed: %v", err)
    }
    if err := s.DB.WithContext(ctx).AutoMigrate(&greeting{}); err != nil {
        smoke.Fail("MIGRATE failed: %v", err)
    }
    g := greeting{Message: "hello"}
    if err := s.DB.WithContext(ctx).Create(&g).Error; err != nil {
        smoke.Fail("CREATE failed: %v", err)
    }
    var loaded greeting
    if err := s.DB.WithContext(ctx).First(&loaded, 1).Error; err != nil {
        smoke.Fail("READ failed: %v", err)
    }
    if err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
        return tx.Model(&greeting{}).Where("id = 1").Update("message", "world").Error
    }); err != nil {
        smoke.Fail("TX failed: %v", err)
    }
    if err := s.DB.WithContext(ctx).First(&loaded, 1).Error; err != nil {
        smoke.Fail("TX-READ failed: %v", err)
    }
    fmt.Println("SQLite round trip OK: sqlite_version=", version, "final=", loaded.Message)
}
```

**conf/app.properties** —— 实际使用的完整配置面（复制自 `examples/basic/conf/app.properties`）：

```properties
# 内存数据库；每个连接都会打开自己的 :memory: 存储，因此必须把连接池钉在
# 单连接上，内存往返才稳定（见 §4.1）。
spring.gorm.primary.backend=sqlite
spring.gorm.primary.file=:memory:
spring.gorm.primary.journal-mode=wal
spring.gorm.primary.busy-timeout=5000
spring.gorm.primary.foreign-keys=true
spring.gorm.primary.max-open-conns=1

# 文件型数据库展示更典型的多连接配置。
# spring.gorm.file.backend=sqlite
# spring.gorm.file.file=/tmp/go-spring-example.db
# spring.gorm.file.max-open-conns=8
```

**验证**（与 `examples/basic/check.sh` 同构）：

```bash
./check.sh          # 运行冒烟；成功时输出 "SQLite round trip OK: ..." 与 "SMOKE OK"
# 或在 examples/basic/ 下直接 go run . —— smoke.Run 会切到示例源码目录并自断言
grep "SQLite round trip OK:" smoke.out    # 必须打印；仅看退出码不算证明
```

外部依赖：**零** —— SQLite 进程内、驱动纯 Go（无 cgo，可任意交叉编译）。这是唯一
冒烟测试不需要 docker 的 gorm 方言 starter。

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-gorm-sqlite
  └─ init(): gs.Module(gs.OnProperty("spring.gorm"), ...)   —— 注册在 starter.go
        │
gs.Run()
  ├─ OnProperty("spring.gorm") 仅在存在 ≥1 条目时触发
  ├─ conf.BindByBackend 绑定 backend 指向本方言的条目，每个 → Config（value tag；file/journal-mode 过 expr 校验）
  ├─ build(): Config → Spec{Dialector: glebarez/sqlite.Open(DSN), Pool,
  │          Service: label.ServiceLabel("gorm:sqlite", c.File)}
  ├─ newClient（注入 *outbound.Runtime；按 ${driver} 选 Driver）：DefaultDriver.CreateClient → gormcore.Open:
  │    gorm.Open → applyPoolSQL（连接池旋钮）→ observe 插件
  │    → 治理：ApplyCallbacks 替换六个 gorm processor → *DB
  ├─ ping 时启动探测：gormcore.StartupPing（HealthCheck → Ping，受 ping-timeout 约束）—— 在装配完成之后
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close)；health=true 时
  │    Provide health.Indicator "gorm:sqlite:<name>"
  └─ SIGTERM → DB.Close(): 关 exec.Close → closers（sqlite 无）→ 关连接池
```

没有 TLS 注册（无传输层）、没有 discovery 拨号器（"服务器"就是文件路径）——
`build` 的注释明确写了这一点。

### 2.2 一次查询的逐层走读

`db.WithContext(ctx).First(&g, 1)`：

1. gormcore 的 `ApplyCallbacks` 已把 gorm 的 `gorm:query` processor *替换*为
   resilience 回调。回调调用 observe 插件的 `Plugin.Operation(tx, "query")` 构造
   `chain.Operation`（名称、`db.system=sqlite`、`db.operation`、SQL 与访问 tag；
   插件在共享 statement 的 dry-run session 上空跑方言 processor 取得 SQL，
   `starter-gorm/observe/plugin.go`），并把它显式传给 `chain.Run`（不挂在 ctx 上）。
2. executor 由 `runtime.ExecutorFor` 组装，在实例的治理策略（timeout/retry/breaker，
   放火时还有 fault 注入器）下运行。`gorm.ErrRecordNotFound` 视为成功，"无行"
   不会触发熔断（`starter-gorm/resilience/callbacks.go:runGuard`）。
3. 原 processor 执行：连接池取连接（SQLite：`:memory:` 的唯一连接，或文件库的 N
   个连接之一 —— 每个连接都会按 DSN 重新应用 `_pragma` 设置）、语句构建、行扫描。
4. executor 链最外层的 outbound observe 层发射信号：call span（含 SQL）、call 级
   `db.client.operation.duration`、attempt 级 `db.client.attempt.duration`、
   `db.client.active_requests`，以及那一条访问日志（错误 → Warn；无 SQL 的成功 →
   Info；带 SQL 的成功 → Debug）。
5. executor 包装把拒绝信号（`ErrCircuitOpen` 等）传播到 `tx.Error`。

---

## 3. 逐 key 行为参考

key 位于 `spring.gorm.<name>.*`。共享的 `gormcore.PoolSettings` keys（8 个：连接池、
`ping`/`ping-timeout`、`health`、`slow-threshold`）见
[gormcore USAGE §3](../starter-gorm/USAGE_CN.md) 的逐 key 表。

### 3.1 SQLite 特有 key（`config.go`）

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|------------|---------|
| `driver` | string | `""` | 按 bean 名选择 `Driver`；空 = 容器中的默认 `DefaultDriver`。 | 指定不存在的 bean → 构造失败。 |
| `file` | string | — **必填**（expr `$ != ''`） | SQLite 路径或 `:memory:`；DSN() 的唯一来源。 | 空 → 绑定期 expr 失败，实例（及应用）启动失败。 |
| `journal-mode` | string | `wal` | 追加为 `_pragma=journal_mode(wal)`。取值 wal/delete/truncate/persist/memory/off（绑定期 expr 校验枚举；SQLite 语义见 [pragma 文档](https://sqlite.org/pragma.html#pragma_journal_mode)）。空字符串则完全省略该 pragma（config.go:64）。 | `memory`/`off` 削弱持久性；非法模式 → 绑定期 expr 失败。 |
| `busy-timeout` | int（毫秒） | 5000 | `_pragma=busy_timeout(5000)`；并发写者等待而不是报 `SQLITE_BUSY`。`0` 省略该 pragma；负值在绑定期报错。 | 太小 + 并发写者 → 查询期 `database is locked`，而非启动期。 |
| `foreign-keys` | bool | true | 为 true 时追加 `_pragma=foreign_keys(1)`；**false 是省略 pragma，而不是发 `foreign_keys(0)`**（config.go:70）。⚠ 逐连接生效：经 DSN 对池中每个连接生效。 | 期望 `foreign-keys=false` 时仍有关联约束 → 约束静默不生效（SQLite 默认本就关闭）。 |
| `max-open-conns`（共享池 key） | int | 0 | ⚠ 与 `file=:memory:` 组合必须为 `1` —— 见 §4.1。 | 缺失 → 间歇性 "table not found" / 写丢失。 |

### 3.2 已移除的 key

`service-name`、`scheme`、`discovery` 曾随嵌入的 `gormcore.Common` 绑定，但 sqlite 的
`build` **从不读取** —— 没有可发现的服务器。已于 2026-08 **移除**：sqlite Config 只嵌
入 `gormcore.PoolSettings`（8 键：连接池 + `ping`/`ping-timeout` + `health` +
`slow-threshold`）。现在再设置这些 key 不会被绑定（conf 只绑定结构体字段，其余静默忽略），
因此不会失败，也不会生效。

### 3.3 本方言不存在的 key

`tls.*` —— sqlite 的 Config 根本没有 TLS 块（不同于 mysql/postgresql/sqlserver/clickhouse）；
"传输加密"在这里是文件系统权限问题。

---

## 4. 验证与故障演练

### 4.1 演练：`:memory:` 并发陷阱

成因：`file=:memory:` 时池中**每个连接都打开自己私有的内存库**（SQLite 语义，不是
驱动选择）。`max-open-conns` 未设（0 = 不限）时，AutoMigrate 可能跑在连接 A，插入
跑在连接 B → `no such table`。

演示（examples/basic/ 正是这么钉的：`examples/basic/conf/app.properties:3-8` 设
`max-open-conns=1`）：

```properties
# spring.gorm.primary.max-open-conns=   ← 注释掉即可复现
spring.gorm.primary.file=:memory:
```

```bash
go run .   # 间歇性失败 "no such table: greetings"
# 恢复 max-open-conns=1：
go run .   # 打印 "SQLite round trip OK:"
```

内存态又需要并发的替代方案：**文件库**（`file=/tmp/x.db`，可放 tmpfs），或实现一个自定义
Driver，自己用 `file:file::memory:?cache=shared` DSN 打开 gorm（DSN 构造器不会替你加
`cache=shared`）。

### 4.2 验证接线

```bash
grep "SQLite round trip OK:" smoke.out     # CRUD + 事务往返
curl -s :9370/readyz                        # 引入 starter-actuator 后：gorm:sqlite:<name> 折叠在内
```

每查询可观测项（始终开启）：插件为每个 Create/Query/Update/Delete 构造操作身份；
executor 链最外层的 outbound observe 层发射 span（`db.system=sqlite`，含 SQL）、call 级
`db.client.operation.duration`、attempt 级 `db.client.attempt.duration`、
`db.client.active_requests`，以及那一条访问日志。没有按实例关闭观测的开关。


### 4.3 演练：写者争用下的 busy-timeout

两个实例指向同一个文件库，`busy-timeout=1`，一侧开一个故意的长写事务 —— 另一侧等
约 1ms 即报 `SQLITE_BUSY`。调回默认 5000 再试。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| `:memory:` 上 "no such table" | 池 > 1 连接，各连各的内存库 | `max-open-conns=1`（`:memory:` 必配）。 |
| 并发写下 `database is locked` | `busy-timeout` 太小 / journal-mode 非 wal | 保持默认（`busy-timeout=5000`、`journal-mode=wal`）。 |
| 实例启动失败：expr `$ != ''` | `file` 为空/缺失 | 设置 `file` —— 唯一必填 key。 |
| 外键约束不生效 | `foreign-keys=false`（pragma 被省略，SQLite 默认关闭） | 置 `true`。 |
| 第二个实例看不到第一个的数据 | 文件路径不一致 / 相对路径依赖 cwd | 用绝对路径；示例由 `smoke.Run` 启动，会切到示例源码目录。 |
| 查询无 db.* span/指标/访问日志 | 未引入 starter-otel | 引入 starter-otel；observe 插件始终安装，provider 就绪时每个操作都会声明自己的身份。 |
| 慢查询日志条目格式怪 | `slow-threshold>0` 自 2026-08 起将 GORM 的 warn 输出改经 `go-spring.org/log`（TagAppDef）转发 | 内容是 GORM 的单行文本；嫌吵可按消息过滤。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 方言特有 key | 5 个 value tag（`driver`、`file`、`journal-mode`、`busy-timeout`、`foreign-keys`；共享 `PoolSettings` 见 gormcore USAGE） |
| 必填 | 1（`file`） |
| quickstart 外部依赖 | 0（唯一没有外部依赖的 gorm 方言） |
| 死绑定 key | 0（discovery keys 已于 2026-08 移除） |
| "注意/坑" 条数 | 4 |

设计嫌疑：`foreign-keys=false` 是"省略"
而非"取反"（旋钮不对称）；DSN 构造器表达不了无值 pragma 与
`file::memory:?cache=shared`（config.go:58-61 已注明）；`:memory:` 与连接池的陷阱在
配置面上不可见 —— 启动期没有守卫拒绝 `:memory:` + `max-open-conns != 1` 的组合。
