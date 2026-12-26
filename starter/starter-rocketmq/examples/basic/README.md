# starter-rocketmq Example

Basic usage of starter-rocketmq: publish through the messaging Publisher bean
and consume back through the consumer server.

> Requires RocketMQ service running. `check.sh` starts RocketMQ via docker compose.
> Sibling examples cover `../governance` (rule hot reload) and
> `../observability` (actuator, OTel traces/metrics).

## Smoke Test

```bash
./check.sh
```

`check.sh` creates the topic and runs the publish/consume smoke.
