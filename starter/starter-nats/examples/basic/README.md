# starter-nats Example

Basic usage of starter-nats: pub/sub and queue-group publishing through the
messaging Publisher beans, consumed by the consumer servers, plus one
application middleware bean.

> Requires NATS service running. `check.sh` starts NATS via docker compose.
> Sibling examples cover `../governance` (rule hot reload) and
> `../observability` (actuator, OTel traces/metrics).

## Smoke Test

```bash
./check.sh
```
