# starter-governance-consul

[English](README.md) | [中文](README_CN.md)

> **支持级别：Tier 1** —— 已在 Consul 1.21.5 上由真实后端冒烟验证。见[控制面支持矩阵](../SUPPORT_CN.md)。


用 Consul KV 作为治理规则源。每个控制面 root 独占一个 KV key 和一个
`source.Source[T]`；blocking query 送达变更，非法文档保留 last-good 快照。

```properties
spring.governance.source.backend=consul
spring.governance.source.address=127.0.0.1:8500
spring.governance.source.app-name=order
```

每个 root 的 key 默认是 `<app-name>/governance/<root>.yaml`；
`spring.governance.source.key.<root>` 可覆盖。root 与文档类型是固定的治理词汇：
loadbalance、timeoutretry、ratelimit、circuitbreaker、admission、fault。

示例通过 docker compose 起 dev-mode Consul 并自断言。
