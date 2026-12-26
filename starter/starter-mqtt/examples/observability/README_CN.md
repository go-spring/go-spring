# starter-mqtt observability 示例

展示 MQTT producer/consumer 无需业务侧埋点即可产生的可观测信号：导入 `starter-otel`
和 `starter-actuator` 就是全部接线。冒烟检查 actuator 探针、OTel 指标和导出的
trace span。

> 需要 MQTT broker 运行。`check.sh` 通过 docker compose 启动 Mosquitto。

## 运行

```bash
./check.sh
```
