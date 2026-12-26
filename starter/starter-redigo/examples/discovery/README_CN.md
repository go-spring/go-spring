# starter-redigo discovery 示例

展示 redigo 连接池通过服务发现获取地址而不是配置的 addr：`discovery` 实例声明服务名
`redis-cluster`，由 discovery 后端解析地址，SET/GET 往返落到解析出的端点。

> 需要 Redis 服务运行。`check.sh` 通过 docker compose 启动 Redis。

## 运行

```bash
./check.sh   # 需要 docker 的冒烟
```
