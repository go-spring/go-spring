# starter-go-zero/zrpc etcd Naming Example

[English](README.md) | [中文](README_CN.md)

One zrpc server publishes itself under an etcd key while it serves. Etcd
registration is a native `RpcServerConf` field, so it lives in
`conf/greet.yaml`, not in a starter key and not in the `Server` bean:

```yaml
Etcd:
  Hosts:
    - 127.0.0.1:2379
  Key: greet-rpc
```

A `zrpc.RpcClientConf` that names only the key resolves the address and reaches
the server without knowing it.

## What the self-test asserts

- the server answers when the client is configured with only the etcd key;
- after the process shuts down, `check.sh` asserts nothing remains under
  `greet-rpc`, because zrpc revokes the lease.

The example needs etcd. `check.sh` starts it with the example's
`docker-compose.yml` and skips gracefully when docker is unavailable.

## Smoke test

```bash
./check.sh
```
