# starter-gorm-sqlserver

[English](README.md) | [中文](README_CN.md)

`starter-gorm-sqlserver` provides a SQL Server client wrapper based on gorm for
Go-Spring applications.

## Installation

```bash
go get go-spring.org/starter-gorm-sqlserver
```

## Quick Start

### 1. Import the `starter-gorm-sqlserver` Package

```go
import _ "go-spring.org/starter-gorm-sqlserver"
```

### 2. Configure the gorm Instance

Add gorm configuration in your project's [configuration file](examples/basic/conf/app.properties):

```properties
spring.gorm.primary.backend=sqlserver
spring.gorm.primary.user=sa
spring.gorm.primary.password=Str0ng!Passw0rd
spring.gorm.primary.host=127.0.0.1
spring.gorm.primary.port=1433
spring.gorm.primary.db=master
```

The family prefix names the capability: every `spring.gorm.<name>` entry carrying `backend=sqlserver` is one instance.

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
err := s.DB.Raw("SELECT @@VERSION").Scan(&version).Error
```

## Core Features

The [main.go](examples/basic/main.go) file demonstrates three core GORM features against SQL Server:

* **AutoMigrate**: create the table from a Go struct via `s.DB.AutoMigrate(&KV{})` and verify with
  `s.DB.Migrator().HasTable(&KV{})`.
* **CRUD (Create + First)**: insert a row with `s.DB.Create(...)` and query it back with
  `s.DB.First(&got, "kkey = ?", "key")`.
* **Transaction**: update the row inside `s.DB.Transaction(func(tx *gorm.DB) error { ... })` and confirm the change
  after commit.

## Advanced Features

* **Supports multiple gorm instances**: you can define multiple gorm instances in the configuration file and reference them by name.
* **TLS**: the shared `tls.*` block mapped onto DSN parameters (`enabled`→`encrypt=true`, `insecure-skip-verify`→`TrustServerCertificate=true`, `ca-file`→`certificate`, `server-name`→`hostNameInCertificate`); `cert-file`/`key-file` have no DSN slot and are rejected at bind time.
* **Startup probe**: with `ping=true`, assembly is followed by one connectivity probe bounded by `ping-timeout` (default 1500ms); either succeeds or startup fails. Off by default.
* **Service discovery**: set `service-name` + a `discovery` backend for per-round peer selection with one pool per endpoint; a `host` set alongside is ignored with a warning.
* **Health**: `health=true` (default) contributes the `gorm:sqlserver:<name>` health indicator; `health=false` opts out.
* **Per-instance Driver**: the entry's `driver` key picks a `Driver` bean by name (default `DefaultDriver`).
* **Teardown**: `*gormcore.DB` `Close()` shuts down the executors and closes the pools (called by the gs destroy hook).

See [USAGE.md](USAGE.md) for the full key table and behavior.
