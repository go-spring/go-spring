# starter-gorm-postgresql

[English](README.md) | [中文](README_CN.md)

`starter-gorm-postgresql` provides a PostgreSQL client wrapper based on gorm for
Go-Spring applications.

## Installation

```bash
go get go-spring.org/starter-gorm-postgresql
```

## Quick Start

### 1. Import the `starter-gorm-postgresql` Package

```go
import _ "go-spring.org/starter-gorm-postgresql"
```

### 2. Configure the gorm Instance

Add gorm configuration in your project's [configuration file](examples/basic/conf/app.properties):

```properties
spring.gorm.primary.backend=postgresql
spring.gorm.primary.host=127.0.0.1
spring.gorm.primary.port=5432
spring.gorm.primary.user=postgres
spring.gorm.primary.password=123456
spring.gorm.primary.db=test
spring.gorm.primary.sslmode=disable
```

The family prefix names the capability: every `spring.gorm.<name>` entry carrying `backend=postgresql` is one instance.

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

The [main.go](examples/basic/main.go) file demonstrates three core GORM features against PostgreSQL:

* **AutoMigrate**: create the table from a Go struct via `s.DB.AutoMigrate(&KV{})` and verify with
  `s.DB.Migrator().HasTable(&KV{})`.
* **CRUD (Create + First)**: insert a row with `s.DB.Create(...)` and query it back with
  `s.DB.First(&got, "kkey = ?", "key")`.
* **Transaction**: update the row inside `s.DB.Transaction(func(tx *gorm.DB) error { ... })` and confirm the change
  after commit.

## Advanced Features

* **Supports multiple gorm instances**: you can define multiple gorm instances in the configuration file and reference them by name.
* **TLS**: `sslmode` (`disable`/`allow`/`prefer`/`require`/`verify-ca`/`verify-full`) plus `sslrootcert`/`sslcert`/`sslkey`, or the shared `tls.*` block (paired with `sslmode != disable`; use one certificate key set — setting `tls.ca-file/cert-file/key-file` together with `ssl*` cert keys fails at bind time, regardless of `tls.enabled`).
* **Startup probe**: with `ping=true`, assembly is followed by one connectivity probe bounded by `ping-timeout` (default 1500ms); either succeeds or startup fails. Off by default.
* **Service discovery**: set `service-name` + a `discovery` backend for per-round peer selection with one pool per endpoint; a `host` set alongside is ignored with a warning.
* **Health**: `health=true` (default) contributes the `gorm:postgresql:<name>` health indicator; `health=false` opts out.
* **Per-instance Driver**: the entry's `driver` key picks a `Driver` bean by name (default `DefaultDriver`).
* **Teardown**: `*gormcore.DB` `Close()` shuts down the executors and closes the pools (called by the gs destroy hook).

See [USAGE.md](USAGE.md) for the full key table and behavior.
