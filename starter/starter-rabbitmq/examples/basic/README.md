# starter-rabbitmq Example

Basic usage of starter-rabbitmq: raw AMQP channels (default exchange, direct
exchange, QoS + manual ack), a managed publish through the messaging Publisher
bean, and a managed consumer delivering back to the application Handler.

> Requires RabbitMQ service running. `check.sh` starts RabbitMQ via docker compose.
> Sibling examples cover `../governance` (rule hot reload) and
> `../observability` (actuator, OTel traces/metrics).

## Smoke Test

```bash
./check.sh
```

`check.sh` starts RabbitMQ via docker compose and runs the publish/consume smoke.
