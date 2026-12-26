# starter-mqtt Example

Basic usage of starter-mqtt: publish through the messaging Publisher bean and
consume back through the consumer server.

> Requires MQTT broker running. `check.sh` starts Mosquitto via docker compose.
> Sibling examples cover `../governance` (rule hot reload) and
> `../observability` (actuator, OTel traces/metrics).

## Smoke Test

```bash
./check.sh
```
