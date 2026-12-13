# starter-goframe/grpc Naming Example (etcd)

Two gRPC instances register the same service name into etcd. A client asks for that name, not an
address, and reaches both registered instances.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. The registry must exist before the servers are constructed.** `grpcx.Server.New` snapshots
`gsvc.GetRegistry()` while building the server, so the example installs the etcd registry from
`init`:

```go
registry := etcd.New(etcdAddr())
gsvc.SetRegistry(registry)
grpcx.Resolver.Register(registry)
```

The second call is not cosmetic: `grpcx`'s gRPC resolver builder is registered at package init with
whatever registry existed then (none), so it would not resolve service names. `Resolver.Register`
re-registers the builder with the etcd registry (and calls `gsvc.SetRegistry` again).

**2. Both instances configure the same `name`.** For gRPC, `spring.goframe-grpc.<instance>.name` is
the service name registered under `gsvc`; the listen address differs:

```properties
spring.goframe-grpc.instance-a.addr=127.0.0.1:8101
spring.goframe-grpc.instance-a.name=goframe-grpc-naming
spring.goframe-grpc.instance-b.addr=127.0.0.1:8102
spring.goframe-grpc.instance-b.name=goframe-grpc-naming
```

Each registered endpoint gets its own etcd key, so two instances under one name coexist:

```text
/service/default/default/goframe-grpc-naming/latest/127.0.0.1:8101
/service/default/default/goframe-grpc-naming/latest/127.0.0.1:8102
```

**3. The client resolves by name.** `grpcx.Client.NewGrpcClientConn(serviceName)` turns the name into
a `gsvc://` target and resolves it through the installed registry. The default balancer is
round-robin, so repeated calls reach both instances.

The single `RegisterFunc` receives the gs entry name (`instance-a` / `instance-b`) and puts it into
every response, which is how the caller proves which instance answered.

## Layout

- `main.go`: registry setup, the single `RegisterFunc` that dispatches on the instance name, the
  echo service, and the assertions
- `conf/app.properties`: two entries, same `name`, different `addr`
- `docker-compose.yml`: etcd only; the example runs on the host
- `check.sh`: starts etcd, runs the self-asserting example, tears etcd down

## Manual Testing

Terminal 1:
```bash
docker compose up -d etcd
cd starter/starter-goframe/grpc/example-naming-etcd
go run . -manual
```

Terminal 2, inspect the registry and call each address:
```bash
etcdctl --endpoints=127.0.0.1:2379 get /service --prefix --keys-only
# /service/default/default/goframe-grpc-naming/latest/127.0.0.1:8101
# /service/default/default/goframe-grpc-naming/latest/127.0.0.1:8102

grpcurl -plaintext -d '{"message":"hello"}' 127.0.0.1:8101 echo.EchoService/Echo
# {"message":"instance-a:hello"}
grpcurl -plaintext -d '{"message":"hello"}' 127.0.0.1:8102 echo.EchoService/Echo
# {"message":"instance-b:hello"}
```

Press Ctrl+C to stop; both instances deregister.

## Smoke Test

```bash
./check.sh
```

Needs docker. The script starts etcd, waits for its health check, then runs the example, which
asserts:

1. the registry lists exactly two endpoints for the service name;
2. a by-name client reaches both `instance-a` and `instance-b`;
3. after graceful shutdown the registry lists no endpoint for the service;
4. both listeners are closed.

Exit code 0 means pass. Without docker the script skips.

## Limits worth knowing

- **A late registry is invisible to servers.** The snapshot happens in `grpcx.Server.New`; setting the
  registry after the server is built changes nothing.
- **Registration waits for the listener.** `grpcx` registers when `Start` binds and serves, and
  `Stop` deregisters synchronously before `GracefulStop`. That is why shutdown is the deregistration
  assertion.
- **This example pins etcd's modules to 3.5.9.** The etcd registry requires `client/v3` v3.5.17,
  which is not in the local module cache; the `replace` block uses the cached 3.5.9 modules, which
  are wire-compatible with the 3.5.17 server. Remove the replaces when the pinned versions are
  available.
