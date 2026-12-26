# starter-gorm-mysql discovery example

Shows GORM addressing its database through a discovery backend instead of a
configured addr: the `discovery` instance names `mysql-cluster`, a discovery
backend resolves it, and republishing the backend's endpoint is followed by the
next statement without a restart.

> Requires a running MySQL service. `check.sh` starts MySQL via docker compose.

## Run

```bash
./check.sh   # docker-gated smoke: resolves, republishes the endpoint, switches back
```
