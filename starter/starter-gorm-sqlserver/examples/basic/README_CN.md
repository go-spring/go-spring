# starter-gorm-sqlserver Example

演示 starter-gorm-sqlserver 的 SQL Server 数据库连接。

## 功能验证

- **数据库连接**：通过 GORM 连接 SQL Server
- **版本查询**：执行 `SELECT @@VERSION` 验证连通性

> 需要 SQL Server 服务运行。`check.sh` 通过 docker compose 启动 SQL Server。

## 手动验证

需要先启动 SQL Server：
```bash
# 启动 SQL Server
docker compose up -d

# 运行示例（manual 模式，保持运行）
cd starter/starter-gorm-sqlserver/examples/basic
go run . -manual
```

启动后示例会打印手动模式提示并保持运行，运行期间可用 `curl http://127.0.0.1:9370/readyz` 检查就绪状态。不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

服务保持运行，可以用对应 CLI 工具验证。`Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 SQL Server，运行示例并验证连接，退出码 0 表示通过。
