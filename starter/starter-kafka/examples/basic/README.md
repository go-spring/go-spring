# starter-kafka Example

Basic usage of starter-kafka: publish a message through the messaging Publisher
bean and consume it back through the consumer server.

> Requires Kafka service running. `check.sh` starts Kafka via docker compose.
> Sibling examples cover `../governance` (rule hot reload) and
> `../observability` (actuator, OTel traces/metrics, access logs).

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Kafka via docker compose, creates the topic and runs the
publish/consume smoke.
