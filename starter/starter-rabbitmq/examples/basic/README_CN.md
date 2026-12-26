# starter-rabbitmq Example

starter-rabbitmq 的基本用法：原始 AMQP channel（默认交换机、direct 交换机、QoS +
手动 ack）、通过 messaging Publisher bean 的托管发布，以及由 managed consumer
投递给应用 Handler 的托管消费。

> 需要 RabbitMQ 服务运行。`check.sh` 通过 docker compose 启动 RabbitMQ。
> 其他主题见同级示例：`../governance`（规则热更新）、`../observability`（actuator、
> OTel trace/metrics）。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 RabbitMQ，并运行发布/消费冒烟。
