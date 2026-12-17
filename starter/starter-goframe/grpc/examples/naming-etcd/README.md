# starter-goframe/gRPC Naming (etcd)

[English](README.md) | [中文](README_CN.md)

Two gRPC entries register the same service name into etcd, and a client resolves
that name to both instances without knowing either address.

## What it teaches

**1. The registry is set before construction.** `grpcx.Server.New` snapshots
`gsvc.GetRegistry()`, so the example installs the etcd registry in `init`.
`grpcx.Resolver.Register` re-registers the resolver with the same registry.

**2. The service name comes from config.** Both entries set the same
`spring.goframe-grpc.<name>.name`; that is what they register and what the client
asks for.

**3. Instance identity comes from the entry name.** The one `Driver`, selected by
`spring.goframe-grpc.default-driver`, receives `instance-a` / `instance-b` and echoes
the name as a label (the only thing a driver may do with it), proving both endpoints
answered.

**4. Shutdown deregisters.** The example asserts both keys are gone and both
listeners are closed after the container stops.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-grpc.default-driver=app

spring.goframe-grpc.instance-a.addr=127.0.0.1:18101
spring.goframe-grpc.instance-a.name=goframe-grpc-naming
spring.goframe-grpc.instance-b.addr=127.0.0.1:18102
spring.goframe-grpc.instance-b.name=goframe-grpc-naming
```

`ETCD_ADDR` overrides the default `127.0.0.1:2379`.

## Manual testing

Start etcd first:

```bash
docker compose up -d etcd
go run . -manual
```

In another terminal, watch the registry:

```bash
etcdctl --endpoints=127.0.0.1:2379 get /gsvc --prefix --keys-only
```

Press `Ctrl+C`, then stop etcd with `docker compose down -v`.

## Smoke test

```bash
./check.sh
```

The script starts etcd with docker compose (and skips gracefully when docker is
missing), runs the example's real registration/resolution assertions, requires
`SMOKE OK`, and checks both ports are released on SIGTERM. This is the only
example in the starter that needs an external service.
