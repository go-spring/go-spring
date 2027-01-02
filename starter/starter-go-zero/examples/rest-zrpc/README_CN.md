# starter-go-zero REST + zRPC 联合示例

[English](README.md) | [中文](README_CN.md)

在同一个 Go-Spring 进程中同时运行 `starter-go-zero/rest` 和 `starter-go-zero/zrpc`，通过 Go-Spring 依赖注入让 HTTP 与 gRPC 共享同一个 `*Greeter` 单例 Bean。

## 配置

`conf/app.properties` 配置公共进程级 `ServiceConf` 以及两个协议 starter 的监听地址与原生配置文件：

```properties
spring.go-zero.config-file=conf/service.yaml

spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.config-file=conf/api.yaml

spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.config-file=conf/rpc.yaml
```

`main.go` 注册两个 `Server` bean，每个 family 一个，各以自己的 family 命名。两个都把
共享的 `*service.ServiceConf` 作为可选 bean（`gs.TagArg("?")`）注入，再交给 `NewInstance`：

```go
gs.Provide(func(g *Greeter, shared *service.ServiceConf) StarterGoZeroREST.Server { return &restServer{g: g, shared: shared} },
	gs.IndexArg(1, gs.TagArg("?"))).Name("go-zero-rest")
gs.Provide(func(g *Greeter, shared *service.ServiceConf) StarterGoZeroZRPC.Server { return &zrpcServer{g: g, shared: shared} },
	gs.IndexArg(1, gs.TagArg("?"))).Name("go-zero-zrpc")
```

## 运行冒烟测试

```bash
GOWORK=off go test ./...
GOWORK=off ./check.sh
```

`check.sh` 会依次验证：
1. 调用 `:8888` 的 `GET /greet?name=rest`，共享计数器 +1；
2. 调用 `:8081` 的 `example.v1.Greeter/Greet` 与 `grpc.health.v1.Health/Check`；
3. 调用 `:8888` 的 `GET /stats`，确认跨协议共享计数为 `2`；
4. 发送 `SIGTERM`，确认 `:8888` 与 `:8081` 均优雅关闭且进程以 `0` 退出。
