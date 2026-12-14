# conformance

[English](README.md) | [中文](README_CN.md)

Go-Spring 配置/注册适配器的跨平台一致性探针。

这些是**测试工具，不是用户示例**：它们用来证明单个 starter 的 happy-path 示例覆盖不到的行为。

## 探针

| 目录 | 验证内容 |
|---|---|
| `discovery/consumer` | **外部客户端**注册的实例，Go-Spring 能发现（避免写/读都用我们自己的客户端造成自证循环） |
| `discovery/provider` | Go-Spring 注册的实例在平台侧可见；SIGTERM 后注销；`kill -9` 后最终被剔除 |
| `discovery/both` | **同一个二进制**在 Nacos / Consul 间切换，只改 `conf/app.properties` |
| `discovery/multi` | 同一进程内两个 named discovery backend 共存；一个后端故障不影响另一个 |
| `e2e-http` | 真实注册中心 → 发现 → `loadbalance.Pick` → 真实 HTTP 调用（E2E-02） |
| `discovery/namespace` | namespace A 的 provider 对 namespace B 的 consumer 不可见（仅 Nacos；无 v1 console namespace API 时跳过） |
| `starters` | go-zero/kitex/kratos/goframe server starter 共享的运行时契约：`RegisterFunc` 必填、`register-func` 选择、原生配置与 endpoint 归属（`go test ./starters/...`，无需 docker） |

## 运行

每个探针读取自己目录下的 `conf/app.properties`，所以要在对应目录里启动：

```bash
# 先准备好 Nacos 2.4.3 / 3.2.2，或 127.0.0.1:8500 上的 Consul
cd discovery/consumer && go run .
cd discovery/provider && go run .
cd discovery/both && go run .
cd discovery/multi && go run .

# 自包含：自动起 Nacos（或 NACOS_IMAGE 指定的 Polaris），跑 provider+consumer
cd e2e-http && bash check.sh
```

探针会输出 `FOUND ...`、`NOT_FOUND`、`ERR ...` 等标记；断言失败时以非零退出码结束。

## Polaris（Nacos 协议兼容）

同一套探针可直接跑 Polaris：保持 `backend=nacos`，把
`spring.discovery.<name>.server` 指向 `127.0.0.1:8848`，并同时映射 `8848` 和
`9848`（Polaris 的 Nacos 兼容 gRPC 端口）。不需要改 Go 代码。

## 不在这里的内容

配置边界探针（非法内容 last-good、删除、服务端重启、CLI/env 优先级）属于配置组件自身，放在：
[`starter/starter-config-nacos/conformance`](../../starter/starter-config-nacos/conformance)。
