# starter-go-zero/zrpc Etcd Naming Example

[English](README.md) | [中文](README_CN.md)

One zrpc server publishes itself under an etcd key while it serves. A zrpc client
configured with only that key resolves the address and reaches the server. The
app self-asserts the resolved call and exits non-zero on failure; `check.sh`
additionally asserts the key is revoked after shutdown.

## What it shows

**1. Registration is native, and the `OptionsFunc` turns it on.** The starter
binds only `addr` and `name`; `RpcServerConf.Etcd` is the native registry field:

```go
gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
	return func(_ StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
		conf.Etcd = discov.EtcdConf{
			Hosts: []string{"127.0.0.1:2379"},
			Key:   "greet-rpc",
		}
		return nil, nil
	}
})
```

When `Hosts` and `Key` are both set, zrpc builds an etcd-backed server: it
publishes the address (and keeps a lease alive) before accepting calls, and
revokes the lease on shutdown. No starter key and no extra code are involved.

**2. One key, one address.** The server listens and registers on
`127.0.0.1:8081`; the client names only the key:

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.name=greet-rpc
```

A real deployment usually listens on `0.0.0.0` and lets zrpc substitute the
internal IP.

**3. The client resolves by key.** `zrpc.RpcClientConf.Etcd` (or the
`NewEtcdClientConf` helper) builds an `etcd://` target; there are no endpoints in
the client config:

```go
cli, err := zrpc.NewClient(zrpc.RpcClientConf{
	Etcd:         discov.EtcdConf{Hosts: []string{"127.0.0.1:2379"}, Key: "greet-rpc"},
	Timeout:      3000,
	NonBlock:     true,
	BalancerName: "round_robin",
})
```

**4. No protoc step.** The service is declared by hand with `grpc.ServiceDesc`,
the same shape generated code uses, over the well-known
`google.protobuf.StringValue` message.

**5. etcd comes from docker-compose.** `check.sh` starts the pinned
`quay.io/coreos/etcd:v3.5.17` image (with a healthcheck), waits for
`127.0.0.1:2379`, runs the example on the host, and tears the compose project
down on exit. After the process exits it also checks that nothing remains under
the key.

## Configuration

| Key | Value |
| --- | --- |
| `spring.go-zero-zrpc.addr` | `127.0.0.1:8081` |
| `spring.go-zero-zrpc.name` | `greet-rpc` |
| `RpcServerConf.Etcd.Hosts` | `127.0.0.1:2379` (set in the OptionsFunc) |
| `RpcServerConf.Etcd.Key` | `greet-rpc` (set in the OptionsFunc) |

## Manual testing

Terminal 1, start etcd and keep the server running:

```bash
docker compose up -d etcd
go run . -manual
```

Terminal 2:

```bash
# the etcd key has the live server's address
docker exec starter-go-zero-naming-etcd etcdctl get --prefix greet-rpc

# a generated client stub would use the same key; here grpcurl talks to the address
grpcurl -plaintext -d '{"value":"world"}' 127.0.0.1:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

Press `Ctrl+C` to stop the server, then `docker compose down -v`. The key is
gone after shutdown.

## Smoke test

```bash
GOWORK=off ./check.sh
```

`check.sh` sources `scripts/smoke/lib.sh`, requires docker, starts etcd, waits
for the port, and runs the example. The app builds a client from the etcd key,
calls until the server answers, and exits non-zero if it cannot. After the
graceful stop the script asserts the key is revoked. Exit code 0 means pass;
without docker the script skips with a warning.

## Limits

Single-instance naming proves registration, resolution by name and
deregistration. Load balancing across multiple instances needs multiple
processes registering under the same key; the client's `round_robin` balancer
would then spread calls across them.
