# starter-gorm-postgresql discovery 示例

展示 GORM 通过服务发现获取地址而不是写死 host：`discovery` 实例声明服务名
`postgres-cluster`，由 discovery 后端解析地址；运行中重发布后端端点后，下一条语句
立即走到新端点，无需重启。

> 需要 PostgreSQL 服务运行。`check.sh` 通过 docker compose 启动 PostgreSQL。

## 运行

```bash
./check.sh   # 需要 docker 的冒烟：解析地址、重发布端点、切回原端点
```
