# starter-go-zero/zrpc 可观测性示例

[English](README.md) | [中文](README_CN.md)

一个 go-zero zrpc server，打开 go-zero 自带的两套观测能力：Prometheus 中间件统计每次调用、由
Prometheus agent 暴露指标；tracing 中间件为每次调用开一个客户端 span 和一个服务端 span，由
file batcher 写成 JSON-lines 文件。应用会发真实 gRPC 调用、自己 scrape 指标、再把 span 读回来，
失败以非零码退出。两项断言都离线完成，不需要 collector 或任何外部服务。

## 它讲了什么

**1. 两个 agent 都是原生 `ServiceConf` 字段，由 `OptionsFunc` 设置。** starter 只绑定 `addr`
和 `name`，观测相关的一切归 OptionsFunc：

```go
gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
	return func(c StarterGoZeroZRPC.Config, conf *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
		conf.Middlewares.Trace = true        // 结构体零值是 false，不是 go-zero 的 json 默认值
		conf.Middlewares.Prometheus = true

		conf.Prometheus = prometheus.Config{ // agent 自己的 HTTP 监听
			Host: "127.0.0.1", Port: 9103, Path: "/metrics",
		}
		conf.Telemetry = trace.Config{       // "file" 把 span 写到 Endpoint
			Name: c.Name, Endpoint: "traces/traces.json", Batcher: "file", Sampler: 1.0,
		}
		return nil, nil
	}
})
```

`zrpc.NewServer` 会调用 `RpcServerConf.SetUp`，在 server 接收调用之前启动 Prometheus agent 和
tracing agent。

**2. 同一个进程里 Prometheus 统计两侧。** 示例的 zrpc 客户端打开了同样的两个客户端中间件，所以
每次调用会同时产生 `rpc_client_requests_*` 和 `rpc_server_requests_*` 序列。中间件按
`<namespace>_<subsystem>_<name>` 命名，标签是 method 和 gRPC status code：

```text
rpc_server_requests_code_total{method="/example.v1.Greeter/Greet",code="0"}  ...
rpc_server_requests_code_total{method="/example.v1.Greeter/Greet",code="3"}  ...  # InvalidArgument
rpc_client_requests_code_total{method="/example.v1.Greeter/Greet",code="0"}  ...
```

**3. tracing 是 gRPC metadata 上的 W3C trace context。** 客户端拦截器注入，服务端拦截器提取，
所以一次调用留下共享同一个 trace ID 的客户端 span 和服务端 span。被拒的调用（`""` →
`codes.InvalidArgument`）被标记为 error。两个 span 都以方法名命名，不带前导斜杠。

**4. `Batcher: "file"` 是离线导出器。** `core/trace` 把 `Endpoint` 当文件路径，通过
OpenTelemetry stdout 导出器把每个 span 写成一行 JSON。SDK 会批量聚合，默认每 5 秒 flush 一次，
所以自测会轮询文件。生产应使用 `otlpgrpc`/`otlphttp` + collector；file batcher 用于演示与测试
（它不做轮转）。

**5. starter 仍是两个键。** `addr`、`name` 来自 `spring.go-zero-zrpc`；端口、trace 文件和
中间件开关归 `OptionsFunc`，因为它们是进程级选择：

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.name=greet-observability-rpc
```

**6. 没有 protoc 步骤。** 示例用手写的 `grpc.ServiceDesc` 声明服务——和生成代码同一形状——消息
用 well-known 的 `wrapperspb.StringValue`。

## 自测断言了什么

- 指标端点包含 `rpc_server_requests_code_total` 与 `rpc_client_requests_code_total`，
  `method="/example.v1.Greeter/Greet"`，并且同时有 `code="0"` 和 `code="3"`；
- 同一个 trace 里有一个客户端 span（`SpanKind` 3）、一个服务端 span（`SpanKind` 2）和一个
  error 状态；
- 任一断言失败，应用以非零码退出。

## 手动测试

终端 1 启动服务并保持运行：

```bash
cd starter/starter-go-zero/zrpc/example-observability
go run . -manual
```

终端 2：

```bash
# 原生健康服务
grpcurl -plaintext 127.0.0.1:8081 grpc.health.v1.Health/Check
# -> {"status":"SERVING"}

# 一次成功调用、一次被拒调用
grpcurl -plaintext -d '{"value":"world"}' 127.0.0.1:8081 example.v1.Greeter/Greet
grpcurl -plaintext -d '{"value":""}' 127.0.0.1:8081 example.v1.Greeter/Greet

# 指标走单独端口
curl -s 127.0.0.1:9103/metrics | grep rpc_server_requests_code_total

# batcher 每几秒 flush 一次；每一行是一个 span
cat traces/traces.json
```

验证完毕后按 `Ctrl+C` 停止。Go-Spring 的 Stop 会执行 go-zero 的进程级 shutdown，flush trace
provider。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例；应用自己发调用、scrape 指标、读 trace 文件，然后退出。退出码 0 表示
通过；不需要任何外部服务。
