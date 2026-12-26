# starter-gorm-postgresql discovery example

Shows GORM addressing its database through a discovery backend instead of a
configured host: the `discovery` instance names `postgres-cluster`, a discovery
backend resolves it, and republishing the backend's endpoint is followed by the
next statement without a restart.

> Requires a running PostgreSQL service. `check.sh` starts PostgreSQL via docker
> compose.

## Run

```bash
./check.sh   # docker-gated smoke: resolves, republishes the endpoint, switches back
```
