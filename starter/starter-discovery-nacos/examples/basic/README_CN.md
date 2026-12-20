# starter-discovery-nacos Example

演示 starter-discovery-nacos 的 Nacos 服务注册与发现。

## 功能验证

- **服务注册**：启动时将服务注册到 Nacos
- **服务发现**：通过 Nacos Open API 查询已注册的服务实例
- **自动注销**：进程退出时自动从 Nacos 注销

> 需要 Nacos 服务运行。`check.sh` 通过 docker compose 启动 Nacos。
>
> **Nacos 3.2+**：v1 HTTP API（`/nacos/v1/...`）已移除。示例自身使用 SDK（gRPC），
> 2.x/3.x 都可运行；下文手动 `curl` 命令只适用于 Nacos 2.x，3.x 请用 Nacos 控制台或 SDK。
>
> **Polaris**（Nacos 协议兼容）：同一注册/发现代码可直接使用。用
> `NACOS_IMAGE=polarismesh/polaris-server:v1.19.0-alpha.0-main bash check.sh`
> 对 Polaris 跑冒烟；Polaris 需暴露 8848 + 9848。

## 手动验证

```bash
cd starter-discovery-nacos/examples/basic/README.md
go run . -manual
```

预期输出：
```
instances found: ...
```

需要先启动 Nacos：
```bash
# 启动 Nacos
docker compose up -d

# 运行示例
go run . -manual

# 查看注册的服务
curl 'http://127.0.0.1:8848/nacos/v1/ns/instance/list?serviceName=go-spring'
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Nacos，运行示例并验证注册，退出码 0 表示通过。
