# starter-go-zero/zrpc Observability Example

[English](README.md) | [中文](README_CN.md)

One go-zero zrpc server with the two observation agents go-zero ships switched on: the Prometheus
middleware counts every call and the Prometheus agent serves the numbers, while the tracing
middleware opens a client span and a server span per call and the file batcher writes them to a
JSON-lines file. The app makes real gRPC calls, scrapes its own metrics and reads its own spans
back, and exits non-zero on failure. Both checks are offline; no collector or external service is
needed.

## What it shows

**1. The agents are native `ServiceConf` fields, set by the REPLACE Driver.** The starter binds only
`addr`, `name` and `driver`. Everything observable is the Driver's call:

```go
conf := c.RpcServerConf()
conf.Middlewares.Trace = true        // zero-valued booleans, not go-zero's json defaults
conf.Middlewares.Prometheus = true

conf.Prometheus = prometheus.Config{ // the agent's own HTTP listener
	Host: "127.0.0.1", Port: 9103, Path: "/metrics",
}
conf.Telemetry = trace.Config{       // "file" writes spans to Endpoint
	Name: c.Name, Endpoint: "traces/traces.json", Batcher: "file", Sampler: 1.0,
}

svr := zrpc.MustNewServer(conf, func(s *grpc.Server) { ... })
```

`zrpc.NewServer` calls `RpcServerConf.SetUp`, which starts the Prometheus agent and the tracing
agent before the server accepts calls.

**2. Prometheus counts both sides in one process.** The example's zrpc client switches on the same
two client middlewares, so each call produces `rpc_client_requests_*` and `rpc_server_requests_*`
series. The middleware names them `<namespace>_<subsystem>_<name>`, labelled by method and gRPC
status code:

```text
rpc_server_requests_code_total{method="/example.v1.Greeter/Greet",code="0"}  ...
rpc_server_requests_code_total{method="/example.v1.Greeter/Greet",code="3"}  ...  # InvalidArgument
rpc_client_requests_code_total{method="/example.v1.Greeter/Greet",code="0"}  ...
```

**3. Tracing is W3C trace context over gRPC metadata.** The client interceptor injects the context,
the server interceptor extracts it, so one call leaves a client span and a server span sharing one
trace ID. The refused call (`""` → `codes.InvalidArgument`) is flagged as an error. Both spans are
named after the method, without the leading slash.

**4. `Batcher: "file"` is the offline exporter.** `core/trace` treats `Endpoint` as a file path and
writes each span as one JSON line through the OpenTelemetry stdout exporter. The SDK batches spans
and flushes every 5 seconds by default, so the self-test polls the file. Production would use
`otlpgrpc`/`otlphttp` and a collector; the file batcher is for demos and tests (it does no
rotation).

**5. The starter stays three keys.** `addr`, `name` and `driver` come from
`spring.go-zero-zrpc.<name>`; the ports, the trace file and the middleware switches belong to the
Driver because they are process-level choices, not per-instance settings:

```properties
spring.go-zero-zrpc.api.driver=observabilityDriver
spring.go-zero-zrpc.api.addr=127.0.0.1:8081
spring.go-zero-zrpc.api.name=greet-observability-rpc
```

**6. No protoc step.** The example declares its service by hand with `grpc.ServiceDesc`, the same
shape generated code uses, and uses the well-known `wrapperspb.StringValue` message.

## What the self-test asserts

- the metrics endpoint holds `rpc_server_requests_code_total` and `rpc_client_requests_code_total`
  with `method="/example.v1.Greeter/Greet"` and both `code="0"` and `code="3"`;
- one trace holds a client span (`SpanKind` 3), a server span (`SpanKind` 2) and an error status;
- the application exits non-zero if either assertion fails.

## Manual testing

Terminal 1, start the server and keep it running:

```bash
cd starter/starter-go-zero/zrpc/example-observability
go run . -manual
```

Terminal 2:

```bash
# native health service
grpcurl -plaintext 127.0.0.1:8081 grpc.health.v1.Health/Check
# -> {"status":"SERVING"}

# one successful call, one refused call
grpcurl -plaintext -d '{"value":"world"}' 127.0.0.1:8081 example.v1.Greeter/Greet
grpcurl -plaintext -d '{"value":""}' 127.0.0.1:8081 example.v1.Greeter/Greet

# metrics are served on their own port
curl -s 127.0.0.1:9103/metrics | grep rpc_server_requests_code_total

# the batcher flushes every few seconds; each line is one span
cat traces/traces.json
```

Press `Ctrl+C` to stop. Go-Spring's stop runs go-zero's process-wide shutdown, which flushes the
trace provider.

## Smoke test

```bash
./check.sh
```

`check.sh` builds and runs the example; the app makes the calls, scrapes the metrics endpoint and
reads the trace file, then exits. Exit code 0 means pass; no external service is needed.
