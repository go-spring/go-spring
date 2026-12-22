# starter-gorm-mysql Example

演示 starter-gorm-mysql 的 MySQL 数据库连接。

## 功能验证

- **数据库连接**：通过 GORM 连接 MySQL
- **版本查询**：执行 `SELECT VERSION()` 验证连通性

> 需要 MySQL 服务运行。`check.sh` 通过 docker compose 启动 MySQL。

## 手动验证

需要先启动 MySQL：
```bash
# 启动 MySQL
docker compose up -d

# 运行示例（manual 模式，保持运行）
cd starter/starter-gorm-mysql/examples/basic
go run . -manual
```

启动后示例会打印手动模式提示并保持运行，运行期间可用 `curl http://127.0.0.1:9370/readyz` 检查就绪状态。不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

服务保持运行，可以用对应 CLI 工具验证。`Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 MySQL，运行示例并验证连接，退出码 0 表示通过。

## 可观测（`otel` profile）

`conf/app-otel.properties` 把 tracing 切到 `127.0.0.1:4317` 的 OTLP/gRPC；metrics 仍在
actuator 的 `/metrics` 上。导入 `starter-otel` 与 `starter-gorm-mysql` 就是全部接线——
示例里没有任何针对组件的埋点代码——所以上面的 CRUD 会同时出现在两根支柱上，`check.sh`
两样都断言：

- **Traces**：`otel` 跑完后，`check.sh` 启动的 Jaeger 里有服务 `gorm-mysql-example` 的
  GORM 查询 span，带 `db.system=mysql`、`db.operation`、`db.statement` 标签——
  observe 插件的 semconv 属性。
- **Metrics**：`/metrics` 上有带 `db_system="mysql"` / `db_operation="create"` 标签的
  `db_client_operation_duration_seconds` 序列（由 `otel` 运行在进程内断言）。连接池
  计数属于 actuator，不是 OTel 指标。

```bash
docker compose --profile otel up -d          # mysql + jaeger
GS_SPRING_PROFILES_ACTIVE=otel go run .      # 冒烟：自断言后退出
```