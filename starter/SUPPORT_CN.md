# 控制面支持级别

[English](SUPPORT.md) | [中文](SUPPORT_CN.md)

本表覆盖对接**配置中心**、**注册中心**、**治理规则源**的 starter，说明每个集成在
真实后端上被验证到什么程度，而不是 API 的完整度。最后验证日期：2026-12-12。

## 级别定义

| 级别 | 含义 | 证据 |
| --- | --- | --- |
| **Tier 1** | 每次控制面冒烟都会跑真实后端；破坏即阻断发布。 | `scripts/check-control-plane.sh` 与 `control-plane-smoke` CI |
| **Tier 2** | 已在真实后端手工验证；因需要额外环境（集群、独立服务）暂未进 CI。 | 该 starter 的 `example/check.sh` + 单测 |
| **Tier 3** | 尚未在真实后端验证；只覆盖 API 契约与接线。 | 单测 / fake client |
| **不支持** | 仅列名，不要假设可用。 | — |

## 矩阵

| 平台 | 配置 | 发现 | 治理规则源 | 测试版本 | 验证方式 |
| --- | --- | --- | --- | --- | --- |
| 本地文件 / 挂载卷 | **Tier 1** | — | — | 宿主机文件系统 | `check-control-plane.sh file` |
| Nacos | **Tier 1** | **Tier 1** | **Tier 1** | 2.4.3、3.2.2（gRPC） | `check-control-plane.sh nacos`；CI matrix |
| Polaris（Nacos 协议兼容） | **Tier 1** | **Tier 1** | **Tier 1** | 1.19.0-alpha | `check-control-plane.sh polaris`；复用同一套 Nacos 示例 |
| Consul | **Tier 1** | **Tier 1** | **Tier 1** | 1.21.5 | `check-control-plane.sh consul`；CI matrix |
| etcd | **Tier 1** | **Tier 1** | **Tier 1** | 3.5 | `check-control-plane.sh etcd`；CI matrix |
| ZooKeeper | — | **Tier 2** | — | 3.9 | `starter-discovery-zookeeper/examples/basic/check.sh/check.sh` |
| Vault | **Tier 2** | — | — | 1.16（KV v2，轮询） | `starter-config-vault/examples/basic/README_CN.md/check.sh` |
| Kubernetes | **Tier 2** | **Tier 2** | **Tier 2** | 1.29+ | 单测（fake clientset）；无集群时示例显式 skip |
| Apollo | **Tier 3** | — | — | — | 接线/单测；本地无镜像 |

说明：

- **namespace 隔离**已覆盖 Nacos 2.x（配置与发现）。Nacos 3.2+ 与 Polaris 没有
  v1 console namespace API，冒烟用例在那里显式 SKIP，不会伪装成通过；其
  namespace/group 映射仍由常规示例覆盖。
- **Kubernetes 没有注册写侧**：实例由平台（EndpointSlice readiness）注册，发现
  starter 只读，不造“假 registry”。
- **Apollo / Vault 不做治理规则源**：它们只有配置语义，所以该列为空是设计决定。
- Sentinel（`starter-governance-sentinel`）是限流 **provider**，不是控制面规则源，
  不在本矩阵范围内。
- 商业托管版（MSE Nacos / TSE Polaris）**尚未验证**。验证前口径是“兼容开源协议”，
  不是“支持商业平台”。

## 本地验证

```bash
bash scripts/check-control-plane.sh all          # Tier 1
bash scripts/check-control-plane.sh namespace    # Nacos namespace 隔离
NACOS_IMAGE=nacos/nacos-server:v3.2.2 bash scripts/check-control-plane.sh nacos
```

Tier 2 通过各自 `examples/basic/check.sh` 验证；Tier 3 只有单测。
