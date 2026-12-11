# starter-grpc-server 示例

一个配置实例，由 `driver` 键指定的 `Driver` bean 装配。starter 不注册服务，所以由 driver 安装应用的拦截器并注册服务。

## 功能

- **gRPC 调用**：`Echo` 往返，请求消息原样返回
- **拦截器**：应用自己的 unary 拦截器要求 `x-app` 元数据
- **元数据**：客户端发送 `x-app`，服务端返回 `x-handler`
- **健康检查**：应用自己挂载标准的 `grpc_health_v1` 健康服务

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/example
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
