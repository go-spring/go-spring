# Control-plane support levels

[English](SUPPORT.md) | [中文](SUPPORT_CN.md)

Support levels for the starters that talk to a **configuration center**, a
**service registry**, or a **governance rule source**. They describe how far
each integration has been proven on a real backend, not how complete its API
is. Last verified: 2026-12-12.

## Levels

| Level | Meaning | Evidence |
| --- | --- | --- |
| **Tier 1** | Backed by a real backend on every control-plane smoke run. A break is a release blocker. | `scripts/check-control-plane.sh` and the `control-plane-smoke` CI workflow |
| **Tier 2** | Verified on a real backend by hand; no CI job because it needs an environment we do not provision (cluster, extra service). | The starter's `example/check.sh` plus unit tests |
| **Tier 3** | Not verified against a real backend yet. Only the API contract and wiring are exercised. | Unit tests / fake clients |
| **Not supported** | Named only; do not assume it works. | — |

## Matrix

| Platform | Config | Discovery | Governance source | Tested versions | How it is verified |
| --- | --- | --- | --- | --- | --- |
| Local files / mounted volumes | **Tier 1** | — | — | host filesystem | `check-control-plane.sh file` |
| Nacos | **Tier 1** | **Tier 1** | **Tier 1** | 2.4.3, 3.2.2 (gRPC) | `check-control-plane.sh nacos`; CI matrix |
| Polaris (Nacos protocol compatible) | **Tier 1** | **Tier 1** | **Tier 1** | 1.19.0-alpha | `check-control-plane.sh polaris`; same Nacos examples |
| Consul | **Tier 1** | **Tier 1** | **Tier 1** | 1.21.5 | `check-control-plane.sh consul`; CI matrix |
| etcd | **Tier 1** | **Tier 1** | **Tier 1** | 3.5 | `check-control-plane.sh etcd`; CI matrix |
| ZooKeeper | — | **Tier 2** | — | 3.9 | `starter-discovery-zookeeper/examples/basic/check.sh/check.sh` |
| Vault | **Tier 2** | — | — | 1.16 (KV v2, polling) | `starter-config-vault/examples/basic/README_CN.md/check.sh` |
| Kubernetes | **Tier 2** | **Tier 2** | **Tier 2** | 1.29+ | unit tests (fake clientset); examples skip without a cluster |
| Apollo | **Tier 3** | — | — | — | wiring/unit tests; no local image |

Notes:

- **Namespace isolation** is covered for Nacos 2.x (config and discovery). Nacos
  3.2+ and Polaris expose no v1 console namespace API, so the smoke case skips
  there instead of faking a pass; their namespace/group mapping is still
  exercised by the regular examples.
- **Kubernetes has no registry write side.** Instances are registered by the
  platform (EndpointSlice readiness); the discovery starter is read-only and
  there is no "fake registry".
- **Apollo and Vault are not governance rule sources.** They carry configuration
  only, so they are absent from that column by design.
- Sentinel (`starter-governance-sentinel`) is a rate-limit *provider*, not a
  control-plane source, and is out of scope for this matrix.
- Commercial managed offerings (MSE Nacos, TSE Polaris) have **not** been
  verified. Until they are, the claim is "compatible with the open-source
  protocol", not "supports the managed platform".

## Verifying locally

```bash
bash scripts/check-control-plane.sh all          # Tier 1
bash scripts/check-control-plane.sh namespace    # Nacos namespace isolation
NACOS_IMAGE=nacos/nacos-server:v3.2.2 bash scripts/check-control-plane.sh nacos
```

Tier 2 starters are verified by running their own `examples/basic/check.sh`; Tier 3
starters have unit tests only.
