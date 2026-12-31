# starter-grpc/server 示例

[English](README.md) | [中文](README_CN.md)

最简单的形态：一个配置实例、一个 `Server` bean。监听由 starter 拥有；bean 调 `NewInstance` 拿到标准装配，
再在 `Instance.GRPC` 上注册这个示例的服务——与原生 gRPC server 暴露的是同一个 `grpc.ServiceRegistrar`。
没有别的——没有第二个实例，没有拦截器，没有 TLS。

## 功能

- **gRPC 调用**：`Echo` 往返，请求消息原样返回
- **`Server`**：bean 在 `NewInstance` 之上构建，在 `Instance.GRPC` 上注册业务服务与标准 `grpc_health_v1` 服务
- **bean 与条目同名**：`spring.grpc.api` 由名为 `api` 的 `Server` bean 装配；条目没有自己的 bean 就构造失败
- **元数据**：handler 要求入站 `x-app` 元数据，并返回 `x-handler`
- **健康检查**：应用自己注册 `grpc_health_v1` 并报告 `SERVING`
- **starter 不注册任何服务**：这里提供的一切都是应用的

## 配置

`conf/app.properties`：

```properties
spring.grpc.api.addr=127.0.0.1:9494
spring.grpc.api.max-recv-msg-size=4194304
spring.grpc.api.max-send-msg-size=4194304
spring.grpc.api.max-concurrent-streams=100
spring.grpc.api.keepalive.time=2h
spring.grpc.api.keepalive.timeout=20s
```

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-grpc/server/examples/basic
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
