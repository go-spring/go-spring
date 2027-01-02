# starter-go-zero REST + zRPC Example

[English](README.md) | [中文](README_CN.md)

Runs `starter-go-zero/rest` and `starter-go-zero/zrpc` together in one Go-Spring
process, sharing a single `*Greeter` bean across both HTTP and gRPC endpoints.

## Configuration

`conf/app.properties` enables the shared process-wide `ServiceConf` and both
protocol starters on separate ports:

```properties
spring.go-zero.config-file=conf/service.yaml

spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.config-file=conf/api.yaml

spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.config-file=conf/rpc.yaml
```

`main.go` registers two `Server` beans, one per family, each named after its
own family. Both take the shared `*service.ServiceConf` as an optional bean
(`gs.TagArg("?")`) and hand it to `NewInstance`:

```go
gs.Provide(func(g *Greeter, shared *service.ServiceConf) StarterGoZeroREST.Server { return &restServer{g: g, shared: shared} },
	gs.IndexArg(1, gs.TagArg("?"))).Name("go-zero-rest")
gs.Provide(func(g *Greeter, shared *service.ServiceConf) StarterGoZeroZRPC.Server { return &zrpcServer{g: g, shared: shared} },
	gs.IndexArg(1, gs.TagArg("?"))).Name("go-zero-zrpc")
```

## Smoke test

```bash
GOWORK=off go test ./...
GOWORK=off ./check.sh
```

`check.sh` verifies:
1. `GET /greet?name=rest` on `:8888` increments the shared `Greeter` counter.
2. `example.v1.Greeter/Greet` and `grpc.health.v1.Health/Check` on `:8081` succeed.
3. `GET /stats` on `:8888` observes `count == 2` from both protocols.
4. `SIGTERM` gracefully closes both `:8888` and `:8081` and exits `0`.
