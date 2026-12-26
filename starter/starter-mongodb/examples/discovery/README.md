# starter-mongodb discovery example

Shows the MongoDB client resolving its address through a discovery backend
instead of a configured URI host: the `disc` instance names `mongo-cluster`, a
discovery backend resolves it, and a write/read round-trip reaches the resolved
endpoint.

> Requires a running MongoDB service. `check.sh` starts MongoDB via docker
> compose.

## Run

```bash
./check.sh   # docker-gated smoke
```
