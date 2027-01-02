# conformance

[English](README.md) | [中文](README_CN.md)

Cross-platform conformance probes for Go-Spring's config/registry adapters.
These are **test tools, not user examples**: they exist to prove behavior that
a single starter's happy-path example cannot show.

## Probes

| Directory | What it proves |
|---|---|
| `discovery/consumer` | an instance registered by an **external client** is visible to Go-Spring (no self-write/self-read loop) |
| `discovery/provider` | a Go-Spring instance is visible on the platform, deregisters on SIGTERM, and disappears after `kill -9` |
| `discovery/both` | the **same binary** resolves through Nacos or Consul; only `conf/app.properties` changes |
| `discovery/multi` | two named discovery backends coexist in one process; one failing backend does not decide for the other |
| `e2e-http` | real registry → discovery → `loadbalance.Pick` → real HTTP call (E2E-02) |
| `discovery/namespace` | a provider in namespace A is invisible to a consumer in namespace B (Nacos only; skipped where the v1 console namespace API is absent) |
| `starters` | the runtime contract shared by the go-zero/kitex/kratos/goframe server starters: Driver selection and ambiguity, native-config ownership and endpoint ownership (`go test ./starters/...`, no docker) |
| `config` | config-edge contracts shared by every config starter (invalid content keeps last good, optional delete falls back to default, CLI/env override, required-missing startup failure), switched by a backend argument; Nacos adds server-restart reconnect and namespace isolation |

## Running

Each probe reads the `conf/app.properties` in its own directory, so start it
from there:

```bash
# Nacos 2.4.3 / 3.2.2, or Consul on 127.0.0.1:8500
cd discovery/consumer && go run .
cd discovery/provider && go run .
cd discovery/both && go run .
cd discovery/multi && go run .

# self-contained: starts Nacos (or Polaris via NACOS_IMAGE) and runs provider+consumer
cd e2e-http && bash check.sh
```

The probes print `FOUND ...`, `NOT_FOUND`, or `ERR ...` markers; a probe exits
non-zero when its assertion fails.

## Polaris (Nacos protocol compatible)

The same probes work against Polaris: keep `backend=nacos` and point
`spring.discovery.<name>.server` at `127.0.0.1:8848`; map both `8848` and
`9848` (Polaris's Nacos-compatible gRPC port). No Go code changes.
