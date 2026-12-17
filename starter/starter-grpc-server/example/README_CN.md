# starter-grpc-server 示例

一个配置实例，由应用的 `Driver` bean 装配：它调内建的 `DefaultDriver` 拿到标准装配，再在
`Server.GRPC()` 上注册自己的服务——与原生 gRPC server 暴露的是同一个 `grpc.ServiceRegistrar`。
条目用 `driver=api` 指名这个 bean：内建默认与它并存，空键会是歧义。

## 功能

- **gRPC 调用**：`Echo` 往返，请求消息原样返回
- **`Driver`**：bean 在 `DefaultDriver` 之上构建，在 `Server.GRPC()` 上注册业务服务与标准 `grpc_health_v1` 服务
- **元数据**：handler 要求入站 `x-app` 元数据，并返回 `x-handler`
- **健康检查**：应用自己挂载 `grpc_health_v1` 并报告 `SERVING`
- **starter 不注册任何服务**：落在内建 `DefaultDriver` 上的条目什么服务都不提供；这里提供的一切都是应用的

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
