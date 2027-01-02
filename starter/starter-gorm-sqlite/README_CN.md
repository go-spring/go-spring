# starter-gorm-sqlite

[English](README.md) | [中文](README_CN.md)

`starter-gorm-sqlite` 是 gorm starter 家族的 SQLite 方言：`backend=sqlite` 的
`spring.gorm.<name>` 条目各对应一个 gorm client，复用
`go-spring.org/starter-gorm` 的池/观测/韧性/健康脚手架。底层是 [glebarez/sqlite](https://github.com/glebarez/sqlite)
（纯 Go、零 CGO，基于 [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite)）。

## 安装

```bash
go get go-spring.org/starter-gorm-sqlite
```

## 快速开始

### 1. 导入

```go
import _ "go-spring.org/starter-gorm-sqlite"
```

### 2. 配置

```properties
spring.gorm.primary.backend=sqlite
spring.gorm.primary.file=:memory:
spring.gorm.primary.journal-mode=wal
spring.gorm.primary.busy-timeout=5000
spring.gorm.primary.max-open-conns=1
```

家族前缀表达能力：`backend=sqlite` 的 `spring.gorm.<name>` 条目各对应一个实例。

### 3. 注入

```go
import "go-spring.org/starter-gorm"

type Service struct {
    DB *gormcore.DB `autowire:"primary"`
}
```

### 4. 使用

```go
err := s.DB.AutoMigrate(&Model{})
err = s.DB.Create(&Model{Name: "x"}).Error
```

注入的 bean 是共享的 `gormcore.DB`，完整 gorm API 原样提升可用，每实例健康
指示器（`gorm:sqlite:<name>`）自动并入 actuator readiness。

## 配置

| 键 | 默认 | 说明 |
| --- | --- | --- |
| `driver` | `""` | 按 bean 名选择 `Driver`；空 = 容器中的默认 `DefaultDriver` |
| `file` | —（必填） | 数据库路径，或 `:memory:` |
| `journal-mode` | `wal` | wal / delete / truncate / persist / memory / off（绑定期校验枚举） |
| `busy-timeout` | `5000` | 毫秒（`_busy_timeout` pragma） |
| `foreign-keys` | `true` | 启用 `foreign_keys` pragma |

其余共享的 `gormcore.PoolSettings` 键（连接池、`ping`/`ping-timeout`、`health`、
`slow-threshold`）见 [starter-gorm USAGE](../starter-gorm/USAGE_CN.md) 的逐 key 表。
`:memory:` 每个连接各有一份独立存储，内存往返场景请锁 `max-open-conns=1`。
`tls.*` 与 discovery keys 在本方言不存在（不绑定；设置后静默忽略）。
`*gormcore.DB` 的 `Close()` 在停机时执行（gs destroy 回调）。

## 兼容性

SQLite 是进程内数据库 —— 无 TLS、无服务发现可配置，examples/basic/ 无需 docker。
