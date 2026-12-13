# starter-grpc-server 示例

一个配置实例，服务由单个 `RegisterFunc` bean 注册。这个 bean 拿到实例名，在
`Server.GRPC()` 上注册服务——与原生 gRPC server 暴露的是同一个 `grpc.ServiceRegistrar`。
单个 `RegisterFunc` bean 服务唯一的实例，因此条目不需要 `register-func` 键。

## 功能

- **gRPC 调用**：`Echo` 往返，请求消息原样返回
- **`RegisterFunc`**：bean 在 `Server.GRPC()` 上注册业务服务与标准 `grpc_health_v1` 服务
- **元数据**：handler 要求入站 `x-app` 元数据，并返回 `x-handler`
- **健康检查**：应用自己挂载 `grpc_health_v1` 并报告 `SERVING`
- **没有 bean 就没有 server**：没有 `RegisterFunc` bean 时 starter 不会创建 server

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-grpc-server/example
go run . -manual
```

终端 2，执行验证命令：
```bash
# Echo RPC
grpcurl -plaintext -H 'x-app: go-spring' -d '{"message":"hello"}' \
  localhost:9494 EchoService/Echo
# -> {"message":"hello"}

# 健康检查
grpcurl -plaintext localhost:9494 grpc.health.v1.Health/Check
# -> {"status":"SERVING"}
```

验证完成后 `Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。
