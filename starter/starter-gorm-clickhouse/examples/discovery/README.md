# starter-gorm-clickhouse discovery example

Shows GORM addressing its database through a discovery backend instead of a
configured addr: the `discovery` instance names `clickhouse-cluster`, a
discovery backend resolves it, and republishing the backend's endpoint is
followed by the next statement without a restart.

> Requires a running ClickHouse service. `check.sh` starts ClickHouse via docker
> compose.

## Run

```bash
./check.sh   # docker-gated smoke: resolves, republishes the endpoint, switches back
```
