# starter-gorm-sqlite

[English](README.md) | [中文](README_CN.md)

`starter-gorm-sqlite` is the SQLite dialect of the gorm starter family: one
gorm client per `spring.gorm.<name>` entry carrying `backend=sqlite`, with the
shared pool/observe/resilience/health scaffolding from
`go-spring.org/starter-gorm`.
It uses [glebarez/sqlite](https://github.com/glebarez/sqlite) (pure Go, no
CGO) over [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite).

## Installation

```bash
go get go-spring.org/starter-gorm-sqlite
```

## Quick Start

### 1. Import

```go
import _ "go-spring.org/starter-gorm-sqlite"
```

### 2. Configure

```properties
spring.gorm.primary.backend=sqlite
spring.gorm.primary.file=:memory:
spring.gorm.primary.journal-mode=wal
spring.gorm.primary.busy-timeout=5000
spring.gorm.primary.max-open-conns=1
```

The family prefix names the capability: every `spring.gorm.<name>` entry carrying `backend=sqlite` is one instance.

### 3. Inject

```go
import "go-spring.org/starter-gorm"

type Service struct {
    DB *gormcore.DB `autowire:"primary"`
}
```

### 4. Use

```go
err := s.DB.AutoMigrate(&Model{})
err = s.DB.Create(&Model{Name: "x"}).Error
```

The injected bean is the shared `gormcore.DB`, so the full gorm API promotes
unchanged, with the per-instance health indicator (`gorm:sqlite:<name>`)
folded into actuator readiness.

## Configuration

| Key | Default | Notes |
| --- | --- | --- |
| `driver` | `""` | Driver bean selected by name; empty = the default `DefaultDriver` |
| `file` | — (required) | database path, or `:memory:` |
| `journal-mode` | `wal` | wal / delete / truncate / persist / memory / off (validated at bind) |
| `busy-timeout` | `5000` | milliseconds (`_busy_timeout` pragma) |
| `foreign-keys` | `true` | enable the `foreign_keys` pragma |

The other shared `gormcore.PoolSettings` keys (pool tuning, `ping`/`ping-timeout`,
`health`, `slow-threshold`) are in the per-key table of
[starter-gorm USAGE](../starter-gorm/USAGE.md). `:memory:` gives each
connection its own store, so pin `max-open-conns=1` for a stable in-memory
round trip. `tls.*` and the discovery keys do not exist for this dialect (not bound;
silently ignored if set). `*gormcore.DB` exposes `Close()` for teardown (the gs
destroy callback).

## Compatibility

SQLite is an in-process database — there is no TLS or service discovery to
configure, and no docker image to run for the examples/basic/.
