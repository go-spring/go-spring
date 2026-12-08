# gs-console

[中文](README_CN.md)

`gs-console` is an external [`gs`](../gs) tool that serves a local web workbench for editing, validating, and publishing Go-Spring's six governance rule documents to a backend of your choice (`etcd`, `nacos`, or local `file`), and inspecting convergence via an application's actuator `/governance` endpoint.

## Why it exists

Go-Spring separates governance into six peer control-plane roots (`loadbalance`, `timeoutretry`, `ratelimit`, `circuitbreaker`, `admission`, `fault`), each fed by its own document. Writing those six YAML files by hand or pushing them via `etcdctl` / Nacos UI has two gaps:

1. etcd ships no built-in web console, and Nacos's UI does not know Go-Spring's rule schema.
2. Typos only show up after a push is rejected by the running process.

`gs-console` bridges that gap without becoming a persistent control plane: it runs the exact same `source.Parse[T]` validation used by the governance source starters before writing to the selected backend, derives each root's default key / dataId from `app-name`, and leaves storage, auth, audit, and history to the backend itself.

## Install & Run

Build next to `gs` so `gs console` discovers it automatically:

```bash
go install ./gs/gs
go install ./gs/gs-console

gs console
```

Or run directly:

```bash
cd gs/gs-console
go run . --addr 127.0.0.1:8640
```

Flags:

| Flag | Default | Description |
|---|---|---|
| `--addr` | `127.0.0.1:8640` | Listen address (falls back to an ephemeral loopback port if the default is taken) |
| `--no-open` | `false` | Do not open the browser automatically |
| `-v` / `-vv` | `0` | Increase verbosity (`-v` logs argv and requests, `-vv` logs load/publish details) |
| `--version` | `false` | Print two-line description and version (the `gs` external-tool protocol) |

## Backends & Default Addresses

| Backend | Required fields | Default document address |
|---|---|---|
| `etcd` | `endpoints`, `app-name` (or explicit target) | `/<app-name>/governance/<root>.yaml` |
| `nacos` | `server`, `app-name` (or explicit target) | `<group>/<app-name>-governance-<root>.yaml` (`group` defaults to `DEFAULT_GROUP`) |
| `file` | `dir` (or explicit target) | `<dir>/<root>.yaml` |

Credentials entered in the UI live only in request memory and are never written to disk.

## Testing

Unit tests cover template validity across all 6 roots, address derivation, file atomic writes, HTTP API, validation gating, and the actuator `/governance` proxy:

```bash
cd gs/gs-console
go test -gcflags="all=-N -l" -count=1 ./...
```

Live backend smoke tests (require Docker):

```bash
bash gs/gs-console/example/check.sh        # etcd
bash gs/gs-console/example/check-nacos.sh  # nacos
```
