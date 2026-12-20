# starter-governance-consul

[English](README.md) | [中文](README_CN.md)

> **Support level: Tier 1** — Verified against Consul 1.21.5 by the real-backend smoke suite. See the [control-plane support matrix](../SUPPORT.md).


Consul KV as a governance rule source. Each control-plane root owns one KV key
and one `source.Source[T]`; a blocking query delivers updates, and an invalid
document keeps the last good snapshot.

```properties
spring.governance.source.backend=consul
spring.governance.source.address=127.0.0.1:8500
spring.governance.source.app-name=order
```

Each root's key defaults to `<app-name>/governance/<root>.yaml`;
`spring.governance.source.key.<root>` overrides it. The roots and document types
are the fixed governance vocabulary: loadbalance, timeoutretry, ratelimit,
circuitbreaker, admission, fault.

The examples/basic/main.go brings up a dev-mode Consul via docker compose and self-asserts.
