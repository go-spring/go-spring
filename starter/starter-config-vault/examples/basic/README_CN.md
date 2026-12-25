# starter-config-vault 示例

演示 starter-config-vault 的 Vault 加密配置管理。

## 功能验证

- **加密配置**：从 Vault 读取加密的配置项
- **配置解密**：通过 AES 密钥解密配置值
- **配置热更新**：发布新的加密值后应用实时感知

> 需要 Vault 服务运行。`check.sh` 通过 docker compose 启动 Vault。

## 连接池如何跟随动态配置

连接池自身没有任何刷新逻辑：每条连接记住创建时的 `PoolConfig`，`Get`/`Put` 时年龄超过 `pool.max-conn-age`、或快照与当前 `gs.Dync` 值不同的连接会被关闭。完整讲解见 [starter-config-file 示例](../../starter-config-file/examples/basic/conf/app.properties/README_CN.md)；本目录的 `pool.go` 与 `poolflow.go` 是它的逐字节副本。

## 手动验证

```bash
cd starter-config-vault/examples/basic/README_CN.md
go run . -manual
```

需要先启动 Vault，并把 token 与 AES 解密密钥放进环境（见 `check.sh`）：
```bash
# 启动 Vault
docker compose up -d

export VAULT_TOKEN=root
export GS_CONFIG_DECRYPT_AES_KEY=MTIzNDU2Nzg5MDEyMzQ1Ng==

# 运行示例（manual 模式，保持运行）
go run . -manual
```

服务保持运行，`Ctrl+C` 退出服务。另开一个终端发布新文档，即可看到连接池配置的
变化打印：

```bash
curl -fsS -X POST -H "X-Vault-Token: $VAULT_TOKEN" \
  -d '{"data":{"application.properties":"pool.max-idle=2\npool.max-conn-age=1h\n"}}' \
  http://127.0.0.1:8200/v1/secret/data/gs-config-demo
# 打印：pool config: {MaxIdle:4 MaxConnAge:2s} -> {MaxIdle:4 MaxConnAge:1h0m0s}
```

不带 `-manual` 时，示例对连接池跑完整场景，每次发布的文档都额外带一个加密属性，
因此每次刷新都会重新验证解密；打印 `pool self-test passed` 与
`decrypted password: topsecret` 后退出：

```bash
go run .
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Vault，运行示例并验证配置刷新，退出码 0 表示通过。