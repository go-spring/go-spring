# starter-redigo discovery example

Shows a redigo pool resolving its address through a discovery backend instead
of a configured addr: the `discovery` instance names `redis-cluster`, a
discovery backend resolves it, and a SET/GET round-trip reaches the resolved
endpoint.

> Requires a running Redis service. `check.sh` starts Redis via docker compose.

## Run

```bash
./check.sh   # docker-gated smoke
```
