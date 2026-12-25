# starter-config-consul 示例

演示 starter-config-consul 的 Consul KV 配置管理。

## 功能验证

- **配置加载**：从 Consul KV 读取配置项
- **配置热更新**：通过 Consul API 修改 KV，应用实时感知变化
- **Dync 动态绑定**：通过 `Dync[T]` 绑定配置，自动刷新
- **连接池**：整个 `pool.*` 绑定为一个 `gs.Dync[PoolConfig]`；连接按年龄过期，配置快照失效的连接被退役（见 `pool.go`）

> 需要 Consul 服务运行。`check.sh` 通过 docker compose 启动 Consul。

## 连接池如何跟随动态配置

连接池自身没有任何刷新逻辑：每条连接记住创建时的 `PoolConfig`，`Get`/`Put` 时年龄超过 `pool.max-conn-age`、或快照与当前 `gs.Dync` 值不同的连接会被关闭。完整讲解见 [starter-config-file 示例](../../starter-config-file/examples/basic/conf/app.properties/README_CN.md)；本目录的 `pool.go` 与 `poolflow.go` 是它的逐字节副本。

## 手动验证

```bash
cd starter-config-consul/examples/basic/wiring_test.go
go run . -manual
```

需要先启动 Consul：
```bash
# 启动 Consul
docker compose up -d

# 运行示例（manual 模式，保持运行）
go run . -manual
```

服务保持运行，`Ctrl+C` 退出服务。另开一个终端发布新值，即可看到变化打印：

```bash
curl -fsS -X PUT -d $'pool.max-idle=2\npool.max-conn-age=1h' http://127.0.0.1:8500/v1/kv/gs-config-demo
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

`check.sh` 通过 docker compose 启动 Consul，运行示例并验证配置刷新，退出码 0 表示通过。