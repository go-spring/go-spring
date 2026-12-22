# starter-mongodb Example

演示 starter-mongodb 的 MongoDB 客户端。

## 功能验证

- **健康检查**：验证 MongoDB 集群连通性
- **CRUD 操作**：插入文档、查询文档
- **连接池**：连接池配置和管理

> 需要 MongoDB 服务运行。`check.sh` 通过 docker compose 启动 MongoDB。

## 手动验证

需要先启动 MongoDB：
```bash
# 启动 MongoDB
docker compose up -d

# 运行示例（manual 模式，保持运行）
cd starter/starter-mongodb/examples/basic
go run . -manual
```

启动后示例会打印手动模式提示并保持运行，运行期间可用 `curl http://127.0.0.1:9370/readyz` 检查就绪状态。不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

服务保持运行，可以用对应 CLI 工具验证。`Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 MongoDB，运行示例并验证操作，退出码 0 表示通过。
