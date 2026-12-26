# starter-elasticsearch discovery example

Shows the Elasticsearch client resolving its node addresses through a discovery
backend instead of a configured address: the `disc` instance names `es-cluster`,
a discovery backend resolves it, and republishing the backend's endpoint is
followed by the next call without a restart.

> Requires a running Elasticsearch service. `check.sh` starts Elasticsearch via
> docker compose.

## Run

```bash
./check.sh   # docker-gated smoke: resolves, republishes the endpoint, switches back
```
