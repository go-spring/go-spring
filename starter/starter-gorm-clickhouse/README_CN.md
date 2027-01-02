# starter-gorm-clickhouse

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

`starter-gorm-clickhouse` 提供了基于 gorm 的 clickhouse 客户端封装，
方便在 Go-Spring 服务中快速集成和使用 clickhouse。

## 安装

```bash
go get go-spring.org/starter-gorm-clickhouse
```

## 快速开始

### 1. 引入 `starter-gorm-clickhouse` 包

参见 [main.go](examples/basic/main.go) 文件。

```go
import _ "go-spring.org/starter-gorm-clickhouse"
```

### 2. 配置 gorm 实例

在项目的[配置文件](examples/basic/conf/app.properties)中添加 gorm 配置，比如：

```properties
spring.gorm.primary.backend=clickhouse
spring.gorm.primary.user=default
spring.gorm.primary.password=
spring.gorm.primary.addr=127.0.0.1:9000
spring.gorm.primary.db=default
```

家族前缀表达能力：`backend=clickhouse` 的 `spring.gorm.<name>` 条目各对应一个实例。

### 3. 注入 gorm 实例

参见 [main.go](examples/basic/main.go) 文件。

```go
import "go-spring.org/starter-gorm"

type Service struct {
    DB *gormcore.DB `autowire:"primary"` // 内嵌 *gorm.DB 的包装
}
```

### 4. 使用 gorm 实例

参见 [main.go](examples/basic/main.go) 文件。

```go
var version string
err := s.DB.Raw("SELECT version()").Scan(&version).Error
```

## 核心功能

[main.go](examples/basic/main.go) 演示了 GORM 在 ClickHouse 上的能力。
ClickHouse 是 OLAP 引擎，既不像 OLTP 引擎那样强制唯一索引，也没有标准的多语句
事务，因此示例做了相应适配：

* **AutoMigrate**：通过 `s.DB.AutoMigrate(&KV{})` 由 Go 结构体建表，并使用
  `db.Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)")` 指定
  MergeTree 引擎，再用 `s.DB.Migrator().HasTable(&KV{})` 校验建表结果。
* **CRUD（Create + First + 批量插入 + Count）**：使用 `s.DB.Create(...)` 写入
  一条记录，再通过 `s.DB.First(&got, "kkey = ?", "key")` 查询回读，随后批量
  插入多条记录并用 `s.DB.Model(&KV{}).Count(&count)` 校验总数。
  ClickHouse 无标准多语句事务，因此示例刻意不演示 `Transaction`。

## 高级功能

* **支持多 gorm 实例**：可以在配置文件中定义多个 gorm 实例，并在项目中使用 name 进行引用。
* **TLS**：共享 `tls.*` 块（6 个 key 全生效，支持 mTLS）；开启后切到 native 驱动路径并设置 `opts.TLS`，不发出 `secure_connection`/`https` DSN 参数。
* **启动探测**：`ping=true` 时装配完成后在 `ping-timeout`（默认 1500ms）内探活，不可达则启动失败；默认关闭。
* **服务发现**：配 `service-name` + `discovery` 后端，按治理轮选点、每端点一个连接池；同配的 `addr` 被忽略并告警。
* **健康检查**：`health=true`（默认）注册 `gorm:clickhouse:<name>` health indicator；`health=false` 关闭。
* **实例级 Driver**：条目的 `driver` 键按 bean 名选择 `Driver`（默认 `DefaultDriver`）。
* **停机**：`*gormcore.DB` 的 `Close()` 关闭 executor 并关闭连接池（gs destroy 自动调用）。

完整 key 表与行为见 [USAGE_CN.md](USAGE_CN.md)。
