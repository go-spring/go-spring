# starter-lock-memory

[English](README.md) | [中文](README_CN.md)

`starter-lock-memory` wires [lock.MemoryLocker](../../cloud/lock/)
into Go-Spring under the shared `spring.lock` prefix, so an application can be
wired exactly like a production backend — config keys, bean injection, observe
wrapping, startup probe and health indicator — while running with zero external services. Local development,
demos, and tests of lock-consuming code.

**Not for production multi-replica coordination**: the lock's scope is one
process. Importing it is a statement that this deployment runs a single
instance; for real coordination blank-import starter-lock-redis / -etcd /
-consul / -k8s instead.

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `backend` | required | Must be `memory`; this is how the starter claims the instance. |
| `health` | `true` | Contributes a `lock-memory:<name>` health.Indicator (readiness/startup probes via starter-actuator). Set `false` to keep it out of the aggregated health report. |
| `ping` | `false` | Runs the probe once at startup and fails boot on error. There is nothing to dial, so the probe takes and releases one lock on the in-process locker. |
| `ping-timeout` | `1500ms` | Bounds the startup probe run by `ping`. |

`ping` / `ping-timeout` / `health` are accepted with the same names, meanings
and defaults as every other backend, so switching an instance to memory is a
one-value change.

Lock timing (TTL, renew, retry) is not configured here: it is carried by the
per-acquire `lock.Option` values; the option set a backend honours differs by
backend — see each backend's docs.

```properties
spring.lock.demo.backend=memory
```

```go
type Demo struct {
    Locker lock.Locker `autowire:"demo"`
}
```

See [cloud/lock/examples/basic](../../cloud/lock/examples/basic/) for a complete
starter-shaped demo over this backend.
