# starter-kratos/grpc naming-etcd example

[English](README.md) | [中文](README_CN.md)

## What it teaches

Native kratos service registration. `OptionsFunc` returns `kratos.Registrar(etcd.New(cli))`, a native `kratos.Option`, so the app publishes `{name, endpoints}` to etcd on start and revokes the lease on stop. The self-test resolves the name back through the same registry and calls the discovered endpoint.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

# The native kratos etcd registrar publishes this name; the self-test
# resolves it back through the same registry.
spring.kratos-grpc.api.addr=127.0.0.1:18141
spring.kratos-grpc.api.name=kratos-naming
spring.kratos-grpc.api.register-func=apiRegister

# The etcd endpoint the OptionsFunc builds the native registry from. Matches
# docker-compose.yml.
kratos.naming.etcd=127.0.0.1:2379
```

## Manual testing

```bash
docker compose up -d etcd ; go run .   # then watch etcdctl get --prefix /microservices/kratos-naming
```

`RunSmoke` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Needs a real etcd. `check.sh` starts `docker-compose.yml`, runs the example, requires `SMOKE OK`, and asserts the etcd key `/microservices/kratos-naming` is gone after shutdown. It skips gracefully when docker is unavailable.
