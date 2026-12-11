# starter-go-zero/zrpc Etcd Naming Example

[English](README.md) | [中文](README_CN.md)

Two zrpc instances publish themselves under one etcd key while they serve. A zrpc client configured
with only that key resolves both addresses and reaches both. The app self-asserts the two instances
through the `x-instance` response header and exits non-zero on failure.

## What it shows

**1. Registration is native, and the Driver turns it on.** The starter binds only `driver`, `addr`
and `name`; `RpcServerConf.Etcd` is the native registry field. A REPLACE Driver fills it before
building the server:

```go
conf := c.RpcServerConf()
conf.Etcd = discov.EtcdConf{
	Hosts: []string{"127.0.0.1:2379"},
	Key:   "greet-rpc",
}

svr, err := zrpc.NewServer(conf, func(s *grpc.Server) {
	s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.greeter})
})
```

When `Hosts` and `Key` are both set, zrpc builds an etcd-backed server: it publishes the instance
(and keeps the key alive) before accepting calls, and revokes it on shutdown. No starter key and no
extra code are involved.

**2. One key, two instances.** Both configured entries use the same `Key`, so etcd holds two values
under `greet-rpc/*`, one per lease. The client names only the key:

```properties
spring.go-zero-zrpc.api.driver=namingDriver
spring.go-zero-zrpc.api.addr=127.0.0.1:8081
spring.go-zero-zrpc.api.name=greet-rpc

spring.go-zero-zrpc.admin.driver=namingDriver
spring.go-zero-zrpc.admin.addr=127.0.0.1:8082
spring.go-zero-zrpc.admin.name=greet-rpc
```

The instances listen on `127.0.0.1`, which is also what they register, because zrpc publishes the
`ListenOn` address as its value. A real deployment usually listens on `0.0.0.0` and lets zrpc
substitute the internal IP.

**3. The client resolves by key.** `zrpc.RpcClientConf.Etcd` (or the `NewEtcdClientConf` helper)
builds an `etcd://` target; there are no endpoints in the client config:

```go
cli, err := zrpc.NewClient(zrpc.RpcClientConf{
	Etcd:         discov.EtcdConf{Hosts: []string{"127.0.0.1:2379"}, Key: "greet-rpc"},
	Timeout:      3000,
	NonBlock:     true,
	BalancerName: "round_robin",
})
```

`round_robin` makes both registered addresses take turns, so a few calls reach both. The unary
interceptor stamps each instance's name into `x-instance`; the app counts per-instance replies and
requires both to be non-zero.

**4. No protoc step.** The service is declared by hand with `grpc.ServiceDesc`, the same shape
generated code uses, over the well-known `google.protobuf.StringValue` message.

**5. etcd comes from docker-compose.** `check.sh` starts the pinned `quay.io/coreos/etcd:v3.5.17`
image (with a healthcheck), waits for `127.0.0.1:2379`, runs the example on the host, and tears the
compose project down on exit.

## Configuration

| Key | Value |
| --- | --- |
| `spring.go-zero-zrpc.api.addr` | `127.0.0.1:8081` |
| `spring.go-zero-zrpc.admin.addr` | `127.0.0.1:8082` |
| `spring.go-zero-zrpc.*.driver` | `namingDriver` |
| `spring.go-zero-zrpc.*.name` | `greet-rpc` |
| `RpcServerConf.Etcd.Hosts` | `127.0.0.1:2379` (set in the Driver) |
| `RpcServerConf.Etcd.Key` | `greet-rpc` (set in the Driver) |

## Manual testing

Terminal 1, start etcd and keep the two instances running:

```bash
docker compose up -d etcd
go run . -manual
```

Terminal 2:

```bash
# the etcd key has one entry per live instance
docker exec starter-go-zero-naming-etcd etcdctl get --prefix greet-rpc

# a generated client stub would use the same key; here grpcurl talks to one address
grpcurl -plaintext -d '{"value":"world"}' 127.0.0.1:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

Press `Ctrl+C` to stop the servers, then `docker compose down -v`.

## Smoke test

```bash
GOWORK=off ./check.sh
```

`check.sh` sources `scripts/smoke/lib.sh`, requires docker, starts etcd, waits for the port, and runs
the example. The app builds a client from the etcd key, calls until both instances have answered,
and exits non-zero if either is missing. Exit code 0 means pass; without docker the script skips
with a warning. The compose project is removed on exit.
