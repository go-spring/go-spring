# starter-otel observability-stack 示例

一个只通过 `starter-otel` + `log` 接线的小型发射端应用，同时写出三路信号：

- trace 经 OTLP/gRPC 发往 `127.0.0.1:4317`；
- metrics 暴露在 `http://127.0.0.1:9090/metrics`；
- 带 `trace_id`/`span_id` 的结构化 JSON 日志写入 `./logs/app.log`。

各后端栈只改变信号落点，应用及其配置完全不变。冒烟脚本断言信号确实落入各后端：

| 栈 | Compose | 后端 | 验证内容 |
| --- | --- | --- | --- |
| classic（默认） | `docker-compose.yml` | 直连 Jaeger + Prometheus + Promtail/Loki | Jaeger trace、Prometheus metric、Loki log |
| `2-collector` | `stacks/2-collector/` | OTel Collector 扇出到 Jaeger + Prometheus + Loki | 同上三个后端 |
| `3-lgtm` | `stacks/3-lgtm/` | OTel Collector 到 Tempo + Prometheus + Loki + Grafana | Tempo trace、Prometheus metric、Loki log |
| `5-elastic` | `stacks/5-elastic/` | OTel Collector 到 Elasticsearch + Kibana | traces/logs/metrics 索引里都有文档 |

## 运行

```bash
./scripts/smoke-test.sh                 # classic
./scripts/smoke-test.sh 2-collector
./scripts/smoke-test.sh 3-lgtm
./scripts/smoke-test.sh 5-elastic
```

所需镜像已缓存在本机；`smoke-test.sh` 退出时会自动清理 compose 工程。手动排查时，
按对应 compose 文件拉起栈后在本目录 `go run .`，再打开后端 UI：

- Prometheus：http://127.0.0.1:9099
- Jaeger：http://127.0.0.1:16686
- Grafana（collector / LGTM 栈）：http://127.0.0.1:3000
- Kibana（Elastic 栈）：http://127.0.0.1:5601
