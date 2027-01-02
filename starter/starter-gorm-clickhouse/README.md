# starter-gorm-clickhouse

[English](README.md) | [中文](README_CN.md)

`starter-gorm-clickhouse` provides a ClickHouse client wrapper based on gorm for
Go-Spring applications.

## Installation

```bash
go get go-spring.org/starter-gorm-clickhouse
```

## Quick Start

### 1. Import the `starter-gorm-clickhouse` Package

```go
import _ "go-spring.org/starter-gorm-clickhouse"
```

### 2. Configure the gorm Instance

Add gorm configuration in your project's [configuration file](examples/basic/conf/app.properties):

```properties
spring.gorm.primary.backend=clickhouse
spring.gorm.primary.user=default
spring.gorm.primary.password=
spring.gorm.primary.addr=127.0.0.1:9000
spring.gorm.primary.db=default
```

The family prefix names the capability: every `spring.gorm.<name>` entry carrying `backend=clickhouse` is one instance.

### 3. Inject the gorm Instance

```go
import "go-spring.org/starter-gorm"

type Service struct {
    DB *gormcore.DB `autowire:"primary"` // wrapper embedding *gorm.DB
}
```

### 4. Use the gorm Instance

```go
var version string
err := s.DB.Raw("SELECT version()").Scan(&version).Error
```

## Core Features

The [main.go](examples/basic/main.go) file demonstrates GORM against ClickHouse.
ClickHouse is an OLAP engine — it does not enforce unique indexes the way OLTP
engines do, and it has no standard multi-statement transactions — so this
example is adapted accordingly:

* **AutoMigrate**: create the table from a Go struct via `s.DB.AutoMigrate(&KV{})`
  with a MergeTree engine set through `db.Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)")`,
  and verify with `s.DB.Migrator().HasTable(&KV{})`.
* **CRUD (Create + First + batch insert + Count)**: insert a row with
  `s.DB.Create(...)`, read it back with `s.DB.First(&got, "kkey = ?", "key")`,
  then batch-insert more rows and verify the total via `s.DB.Model(&KV{}).Count(&count)`.
  Transactions are intentionally not demonstrated: ClickHouse has no standard
  multi-statement transactions.

## Advanced Features

* **Supports multiple gorm instances**: you can define multiple gorm instances in the configuration file and reference them by name.
* **TLS**: the shared `tls.*` block (all 6 keys live, including mTLS); enabling it switches to the native driver path and sets `opts.TLS` — no `secure_connection`/`https` DSN parameter is emitted.
* **Startup probe**: with `ping=true`, assembly is followed by one connectivity probe bounded by `ping-timeout` (default 1500ms); either succeeds or startup fails. Off by default.
* **Service discovery**: set `service-name` + a `discovery` backend for per-round peer selection with one pool per endpoint; an `addr` set alongside is ignored with a warning.
* **Health**: `health=true` (default) contributes the `gorm:clickhouse:<name>` health indicator; `health=false` opts out.
* **Per-instance Driver**: the entry's `driver` key picks a `Driver` bean by name (default `DefaultDriver`).
* **Teardown**: `*gormcore.DB` `Close()` shuts down the executors and closes the pools (called by the gs destroy hook).

See [USAGE.md](USAGE.md) for the full key table and behavior.
