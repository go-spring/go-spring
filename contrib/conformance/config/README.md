# config

[English](README.md) | [中文](README_CN.md)

Shared config-edge conformance probe: the config contracts every config
starter must honor, driven through one `check.sh <backend>` instead of a copy
per starter.

## Layout

| Path | Role |
|---|---|
| `probe/` | one binary importing all seven config starters (apollo, consul, etcd, file, k8s, nacos, vault); the backend is chosen only by `conf/app.properties` |
| `publish/` | writes or deletes the probe document through each backend's own API (`publish <backend> [--namespace <id>] set <key> <content>` / `delete <key>`) |
| `mock-apollo/` | stand-in Apollo server for the `apollo` backend; serves the endpoints agollo drives and exposes `/publish` / `/delete` for `publish` |
| `mock-k8s/` | stand-in Kubernetes API server for the `k8s` backend; serves the ConfigMap GET plus the informer's list + watch and exposes `/publish` / `/delete` for `publish` |
| `check.sh` | runs the assertions against one backend: `bash check.sh <apollo\|consul\|etcd\|file\|k8s\|nacos\|vault>` |

## What it proves

- invalid content keeps the last good value: publishing `demo.message=oops` makes the refresh fail and the bound int stays at 42
- deleting an optional import falls back to the default (`VALUE=0`)
- `-Ddemo.message=7` overrides the remote value
- `GS_DEMO_MESSAGE=8` overrides the remote value
- a required import whose key is missing fails startup (non-zero exit)
- Nacos only: server restart reconnects and resumes watching; namespace isolation (skipped where the v1 console namespace API is absent)

## Backends

| Backend | Backend provisioning | Extra assertions |
|---|---|---|
| `apollo` | `check.sh` starts `mock-apollo` on 127.0.0.1:18080 | none |
| `consul` | caller's `examples/basic` compose, 127.0.0.1:8500 | none |
| `etcd` | caller's `examples/basic` compose, 127.0.0.1:2379 | none |
| `file` | temporary directory written by `publish`, no server | none |
| `k8s` | `check.sh` starts `mock-k8s` on 127.0.0.1:18081 and writes a kubeconfig pointing at it | none |
| `nacos` | caller's `examples/basic` compose, 127.0.0.1:8848 | restart reconnect, namespace isolation |
| `vault` | caller's `examples/basic` compose, 127.0.0.1:8200 | needs `VAULT_TOKEN` (defaults to `root`) |

## Running

Each config starter's `examples/basic/check.sh` calls this script while its
backend is already up (the `apollo`, `k8s`, and `file` runs need no running
server):

```bash
bash contrib/conformance/config/check.sh <backend>
```

The script builds the binaries from this module, works in temporary
directories, and cleans them up on exit.

## Adding a backend

A new config starter joins the shared probe rather than shipping its own: add
it to `probe/`, add a `set` / `delete` branch to `publish/`, add its
`IMPORT` / `MISSING` / `K` case to `check.sh`, and call
`check.sh <backend>` from its `examples/basic/check.sh`.
