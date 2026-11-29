# starter-lock-memory

[English](README.md) | [中文](README_CN.md)

`starter-lock-memory` wires [lock.MemoryLocker](../../cloud/lock/)
into Go-Spring under the shared `spring.lock` prefix, so an application can be
wired exactly like a production backend — config keys, bean injection, observe
wrapping — while running with zero external services. Local development,
demos, and tests of lock-consuming code.

**Not for production multi-replica coordination**: the lock's scope is one
process. Importing it is a statement that this deployment runs a single
instance; for real coordination blank-import starter-lock-redis / -etcd /
-consul / -k8s instead.

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `backend` | required | Must be `memory`; this is how the starter claims the instance. |

Lock timing (TTL, renew, retry) is not configured here: it is carried by the
per-acquire `lock.Option` values, identical across every backend.

```properties
spring.lock.demo.backend=memory
```

```go
type Demo struct {
    Locker lock.Locker `autowire:"demo"`
}
```

See [cloud/lock/example](../../cloud/lock/example/) for a complete
starter-shaped demo over this backend.
