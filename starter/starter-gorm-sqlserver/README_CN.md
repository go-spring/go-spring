# starter-gorm-sqlserver

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

`starter-gorm-sqlserver` 提供了基于 gorm 的 SQL Server 客户端封装，
方便在 Go-Spring 服务中快速集成和使用 Microsoft SQL Server。

## 安装

```bash
go get go-spring.org/starter-gorm-sqlserver
```

## 快速开始

### 1. 引入 `starter-gorm-sqlserver` 包

参见 [main.go](examples/basic/main.go) 文件。

```go
import _ "go-spring.org/starter-gorm-sqlserver"
```

### 2. 配置 gorm 实例

在项目的[配置文件](examples/basic/conf/app.properties)中添加 gorm 配置，比如：

```properties
spring.gorm.primary.backend=sqlserver
spring.gorm.primary.user=sa
spring.gorm.primary.password=Str0ng!Passw0rd
spring.gorm.primary.host=127.0.0.1
spring.gorm.primary.port=1433
spring.gorm.primary.db=master
```

家族前缀表达能力：`backend=sqlserver` 的 `spring.gorm.<name>` 条目各对应一个实例。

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
err := s.DB.Raw("SELECT @@VERSION").Scan(&version).Error
```

## 核心功能

[main.go](examples/basic/main.go) 演示了 GORM 在 SQL Server 上的三项核心能力：

* **AutoMigrate**：通过 `s.DB.AutoMigrate(&KV{})` 由 Go 结构体建表，并使用
  `s.DB.Migrator().HasTable(&KV{})` 校验建表结果。
* **CRUD（Create + First）**：使用 `s.DB.Create(...)` 写入一条记录，再通过
  `s.DB.First(&got, "kkey = ?", "key")` 查询回读。
* **事务（Transaction）**：在 `s.DB.Transaction(func(tx *gorm.DB) error { ... })` 中更新记录，
  提交后再次查询确认字段已变更。

## 高级功能

* **支持多 gorm 实例**：可以在配置文件中定义多个 gorm 实例，并在项目中使用 name 进行引用。
* **TLS**：共享 `tls.*` 块映射到 DSN 参数（`enabled`→`encrypt=true`、`insecure-skip-verify`→`TrustServerCertificate=true`、`ca-file`→`certificate`、`server-name`→`hostNameInCertificate`）；`cert-file`/`key-file` 在 DSN 中无位置，绑定期拒绝。
* **启动探测**：`ping=true` 时装配完成后在 `ping-timeout`（默认 1500ms）内探活，不可达则启动失败；默认关闭。
* **服务发现**：配 `service-name` + `discovery` 后端，按治理轮选点、每端点一个连接池；同配的 `host` 被忽略并告警。
* **健康检查**：`health=true`（默认）注册 `gorm:sqlserver:<name>` health indicator；`health=false` 关闭。
* **实例级 Driver**：条目的 `driver` 键按 bean 名选择 `Driver`（默认 `DefaultDriver`）。
* **停机**：`*gormcore.DB` 的 `Close()` 关闭 executor 并关闭连接池（gs destroy 自动调用）。

完整 key 表与行为见 [USAGE_CN.md](USAGE_CN.md)。
