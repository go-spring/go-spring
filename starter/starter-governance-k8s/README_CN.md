# starter-governance-k8s

[English](README.md) | [中文](README_CN.md)

> **支持级别：Tier 2** —— 使用 fake clientset 单测；无集群时示例显式 skip。见[控制面支持矩阵](../SUPPORT_CN.md)。


用 Kubernetes ConfigMap 作为治理规则源。每个控制面 root 独占一个 ConfigMap
data key 和一个 `source.Source[T]`；client-go informer 送达变更，非法文档保留
last-good 快照。

```properties
spring.governance.source.backend=k8s
spring.governance.source.namespace=default
spring.governance.source.app-name=order
```

每个 root 的定位默认是 `<app-name>-governance/<root>.yaml`
（ConfigMap 名 / data key）；`spring.governance.source.key.<root>` 可覆盖。
`spring.governance.source.kubeconfig` 留空表示 in-cluster，填路径表示本地集群。
本地运行时请同时导出 `KUBECONFIG` 和
`GS_SPRING_GOVERNANCE_SOURCE_KUBECONFIG=$KUBECONFIG`（前者给示例的发布器，
后者给 starter 绑定）。

root 与文档类型是固定的治理词汇：loadbalance、timeoutretry、ratelimit、
circuitbreaker、admission、fault。

示例需要可达集群；没有 `kubectl`/集群时 `check.sh` 会显式 skip；单测使用
fake clientset。
