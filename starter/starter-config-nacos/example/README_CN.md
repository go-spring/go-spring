# starter-config-nacos 示例

演示 starter-config-nacos 的 Nacos 配置管理。

## 功能验证

- **配置加载**：从 Nacos 读取 data-id 对应的配置
- **配置热更新**：通过 Nacos SDK（gRPC）发布新配置，应用实时感知变化
- **Dync 动态绑定**：通过 `Dync[T]` 绑定配置，自动刷新

> 需要 Nacos 服务运行。`check.sh` 通过 docker compose 启动 Nacos。
>
> **Nacos 3.2+**：v1 HTTP API（`/nacos/v1/...`）已移除。示例自身通过 SDK（gRPC）
> 发布配置，2.x/3.x 都可运行；下文手动 `curl` 命令只适用于 Nacos 2.x，3.x 请用
> Nacos 控制台或 SDK。
>
> **Polaris**（Nacos 协议兼容）：同一 provider/配置可直接使用。用
> `NACOS_IMAGE=polarismesh/polaris-server:v1.19.0-alpha.0-main bash check.sh`
> 对 Polaris 跑冒烟；Polaris 需暴露 8848 + 9848（8090 OpenAPI 用于就绪探测）。

## 手动验证

```bash
cd starter-config-nacos/example
go run . -manual
```

需要先启动 Nacos：
```bash
# 启动 Nacos
docker compose up -d

# 运行示例（manual 模式，保持运行）
go run . -manual
```

服务保持运行，`Ctrl+C` 退出服务。另开一个终端发布新值，即可看到变化打印：

```bash
curl -fsS -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=gs-config-demo&group=DEFAULT_GROUP&content=demo.message=manual-1'
# 打印：demo.message: "..." -> "manual-1"
```

不带 `-manual` 时，示例会自己发布一个新值、等待绑定字段热更新，打印
`hot-reload observed: hello-<hhmmss>` 后退出：

```bash
go run .
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Nacos，运行示例并验证配置刷新，随后执行
`../conformance/check.sh`，覆盖 last-good、删除回落、重启重连、CLI/env 优先级和必需缺失
启动失败。退出码 0 表示通过。