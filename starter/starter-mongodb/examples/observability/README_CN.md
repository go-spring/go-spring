# starter-mongodb observability 示例

演示 MongoDB 客户端在没有任何应用侧埋点时的可观测信号：导入 `starter-otel` 和
`starter-actuator` 就是全部接线。示例执行一次写入和一次查询，随后自断言：

- actuator `/health` 和 `/readyz` 探针为 UP；
- `:9370/metrics` 上的 OTel 指标端点提供 Go 运行时指标；
- stdout 导出 MongoDB 操作 span；
- 运行输出里有 MongoDB 访问日志行。

> 需要运行中的 MongoDB 服务。`check.sh` 会通过 docker compose 启动 MongoDB。

## 运行

```bash
./check.sh   # 冒烟测试
```

手动验证模式会让服务保持运行：

```bash
docker compose up -d mongodb
go run . -manual
```
