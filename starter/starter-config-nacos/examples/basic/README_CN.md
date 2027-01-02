# starter-config-nacos 示例

演示 starter-config-nacos 的 Nacos 配置管理。

## 功能验证

- **配置加载**：从 Nacos 读取 data-id 对应的配置
- **配置热更新**：通过 Nacos SDK（gRPC）发布新配置，应用实时感知变化
- **Dync 动态绑定**：通过 `Dync[T]` 绑定配置，自动刷新
- **连接池**：整个 `pool.*` 绑定为一个 `gs.Dync[PoolConfig]`；连接按年龄过期，配置快照失效的连接被退役（见 `pool.go`）

> 需要 Nacos 服务运行。`check.sh` 通过 docker compose 启动 Nacos。
>
> **Nacos 3.2+**：v1 HTTP API（`/nacos/v1/...`）已移除。示例自身通过 SDK（gRPC）
> 发布配置，2.x/3.x 都可运行；下文手动 `curl` 命令只适用于 Nacos 2.x，3.x 请用
> Nacos 控制台或 SDK。
>
> **Polaris**（Nacos 协议兼容）：同一 provider/配置可直接使用。用
> `NACOS_IMAGE=polarismesh/polaris-server:v1.19.0-alpha.0-main bash check.sh`
> 对 Polaris 跑冒烟；Polaris 需暴露 8848 + 9848（8090 OpenAPI 用于就绪探测）。

## 连接池如何跟随动态配置

连接池自身没有任何刷新逻辑：每条连接记住创建时的 `PoolConfig`，`Get`/`Put` 时年龄超过 `pool.max-conn-age`、或快照与当前 `gs.Dync` 值不同的连接会被关闭。完整讲解见 [starter-config-file 示例](../../starter-config-file/examples/basic/conf/app.properties/README_CN.md)；本目录的 `pool.go` 与 `poolflow.go` 是它的逐字节副本。

## 手动验证

```bash
cd starter/starter-config-nacos/examples/basic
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
  -d 'dataId=gs-config-demo&group=DEFAULT_GROUP&content=pool.max-idle%3D2%0Apool.max-conn-age%3D1h'
# 打印：pool config: {MaxIdle:4 MaxConnAge:2s} -> {MaxIdle:4 MaxConnAge:1h0m0s}
```

不带 `-manual` 时，示例发布一份配置，让一条连接超过 `pool.max-conn-age` 并断言它被关闭换新；再发布新配置，断言用旧配置创建的连接被退役、新连接携带新配置；打印 `pool self-test passed` 后退出：

```bash
go run .
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Nacos，运行示例并验证配置刷新，随后执行共享的
`contrib/conformance/config/check.sh nacos`，覆盖 last-good、删除回落、重启重连、CLI/env
优先级和必需缺失启动失败。退出码 0 表示通过。