# starter-redigo observability 示例

演示 redigo 连接池在没有任何应用侧埋点时的可观测信号：导入 `starter-otel` 和
`starter-actuator` 就是全部接线。示例执行一次最小 SET/GET，随后自断言：

- 连接池的 `health.Indicator` 汇聚到 `:9370` 的 `/health` 和 `/readyz`；
- `:9370/metrics` 上的 OTel 指标端点提供 Go 运行时指标；
- stdout 导出 redigo 操作 span；
- 运行输出里有 redigo 访问日志行。

> 需要运行中的 Redis 服务。`check.sh` 会通过 docker compose 启动 Redis。

## 运行

```bash
./check.sh   # 冒烟测试
```

手动验证模式会让服务保持运行：

```bash
docker compose up -d redis
go run . -manual
```
