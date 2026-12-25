# starter-session-memory

[English](README.md) | [中文](README_CN.md)

`starter-session-memory` wires [session.Memory](../../../cloud/experimental/session/)
into Go-Spring under the shared `spring.session` prefix, so an application can be
wired exactly like a production backend — config keys, bean injection — while
running with zero external services. Local development, demos, and tests of
session-consuming code.

**Not for production multi-replica deployments**: sessions live in one process
and are not shared across replicas. Importing it is a statement that this
deployment runs a single instance; for shared sessions blank-import
[starter-session-redis](../starter-session-redis/) instead.

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `backend` | required | Must be `memory`; this is how the starter claims the entry. |
| `clean-interval` | `0` | How often a background sweep drops expired sessions. `0` leaves expiry lazy: an expired session is reclaimed the next time its id is presented. |

```properties
spring.session.main.backend=memory
spring.session.main.clean-interval=1m
```

The bean is named by the instance alone and exported as a
`session.SessionStore`; an application injects it by interface and hands it to
a `session.Manager`:

```go
type Web struct {
    Store session.SessionStore `autowire:"main"`
}
```

Switching this instance to Redis is `backend=redis` plus that backend's keys
(`client`, `key-prefix`) and a blank import of starter-session-redis.

See [cloud/experimental/session/examples/basic](../../../cloud/experimental/session/examples/basic/)
for a complete starter-shaped demo over this backend.
