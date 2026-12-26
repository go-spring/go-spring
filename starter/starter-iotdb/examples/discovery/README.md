# starter-iotdb discovery example

[English](README.md) | [中文](README_CN.md)

Shows the IoTDB client resolving its RPC endpoints through a discovery backend
instead of a configured host: the `disc` instance names `iotdb-cluster`, a
discovery backend resolves it to a live `host:port`, and the starter seeds its
native pool with that endpoint. The dummy `host` in config is ignored with a
warning once `service-name` is set.

> Requires a running IoTDB service. `check.sh` starts IoTDB via docker compose.

## Run

```bash
./check.sh   # the smoke test
```
