# starter-gorm-sqlserver observability 示例

演示 GORM 客户端在没有任何应用侧埋点时的可观测信号：导入 `starter-otel` 和
`starter-actuator` 就是全部接线。示例执行一次 create，随后自断言：

- actuator `/metrics` 上有带 `db_system=microsoft.sql_server` /
  `db_operation=create` 标签的 `db_client_operation_duration_seconds` 指标；
- stdout 输出 GORM 操作 span（带 `db.system=microsoft.sql_server`）；
- 通过 `gormcore.Stats(db.DB)` 和 `s.DB.Stats()` 读取连接池计数；
- 运行输出里的 GORM 访问日志行。

> 需要运行中的 SQL Server 服务。`check.sh` 会通过 docker compose 启动
> SQL Server。

## 运行

```bash
./check.sh   # 冒烟测试
```

手动验证模式会让服务保持运行：

```bash
docker compose up -d sqlserver
go run . -manual
```
