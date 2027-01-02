# starter-gorm-mysql

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

`starter-gorm-mysql` 提供了基于 gorm 的 mysql 客户端封装，
方便在 Go-Spring 服务中快速集成和使用 mysql。

## 安装

```bash
go get go-spring.org/starter-gorm-mysql
```

## 快速开始

### 1. 引入 `starter-gorm-mysql` 包

参见 [main.go](examples/basic/main.go) 文件。

```go
import _ "go-spring.org/starter-gorm-mysql"
```

### 2. 配置 gorm 实例

在项目的[配置文件](examples/basic/conf/app.properties)中添加 gorm 配置，比如：

```properties
spring.gorm.primary.backend=mysql
spring.gorm.primary.user=root
spring.gorm.primary.password=123456
spring.gorm.primary.addr=127.0.0.1:3306
spring.gorm.primary.db=test
```

家族前缀表达能力：`backend=mysql` 的 `spring.gorm.<name>` 条目各对应一个实例。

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
err := s.DB.Raw("SELECT VERSION()").Scan(&version).Error
```

## 核心功能

[main.go](examples/basic/main.go) 演示了 GORM 在 MySQL 上的三项核心能力：

* **AutoMigrate**：通过 `s.DB.AutoMigrate(&KV{})` 由 Go 结构体建表，并使用
  `s.DB.Migrator().HasTable(&KV{})` 校验建表结果。
* **CRUD（Create + First）**：使用 `s.DB.Create(...)` 写入一条记录，再通过
  `s.DB.First(&got, "kkey = ?", "key")` 查询回读。
* **事务（Transaction）**：在 `s.DB.Transaction(func(tx *gorm.DB) error { ... })` 中更新记录，
  提交后再次查询确认字段已变更。

## 高级功能

* **支持多 gorm 实例**：可以在配置文件中定义多个 gorm 实例，并在项目中使用 name 进行引用。
* **TLS**：共享 `tls.*` 块（`enabled`/`ca-file`/`cert-file`/`key-file`/`server-name`/`insecure-skip-verify`）。
* **启动探测**：`ping=true` 时装配完成后在 `ping-timeout`（默认 1500ms）内探活，不可达则启动失败；默认关闭。
* **服务发现**：配 `service-name` + `discovery` 后端，按治理轮选点、每端点一个连接池；同配的 `addr` 被忽略并告警。
* **健康检查**：`health=true`（默认）注册 `gorm:mysql:<name>` health indicator；`health=false` 关闭。
* **实例级 Driver**：条目的 `driver` 键按 bean 名选择 `Driver`（默认 `DefaultDriver`）。
* **停机**：`*gormcore.DB` 的 `Close()` 关闭 executor、注销 TLS 配置并关闭连接池（gs destroy 自动调用）。

完整 key 表与行为见 [USAGE_CN.md](USAGE_CN.md)。
