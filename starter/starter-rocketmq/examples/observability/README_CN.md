# starter-rocketmq observability 示例

展示 RocketMQ producer/consumer 无需业务侧埋点即可产生的可观测信号：导入
`starter-otel` 和 `starter-actuator` 就是全部接线。冒烟跑一次发布/消费往返，
检查 actuator 探针、校验 OTel 指标并断言导出的 trace span。

> 需要 RocketMQ 服务运行。`check.sh` 通过 docker compose 启动 RocketMQ。

## 运行

```bash
./check.sh
```
