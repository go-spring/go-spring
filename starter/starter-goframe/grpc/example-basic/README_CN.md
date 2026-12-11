# starter-goframe/grpc 示例

一个进程里跑两个 goframe gRPC 实例。每个实例由它的 `spring.goframe-grpc.<name>.driver`
键所指定的 `Driver` bean 装配，starter 本身不注册任何服务。

## 功能

- **两个实例**：`api` 在 `:8001`，`admin` 在 `:8011`，各自覆盖 `addr`、`name`、`driver` 三个配置键
- **两种 Driver 形态**：`apiDriver` 替换标准装配——从条目的 `Config.GrpcServerConfig` 出发，
  追加一个原生 unary 拦截器，用 `grpcx.Server.New` 构建 server 并注册服务；`adminDriver`
  在 `DefaultDriver` 之上追加，用 `Server.GRPC()` 注册服务
- **Driver bean 注入**：每个 Driver 构造时注入一个配置 bean，api 实例因此设置标记响应头，
  admin 实例给回声加前缀
- **原生拦截器**：一个 `grpc.UnaryServerInterceptor` 写入 `x-server-tag` 响应头，客户端用
  `grpc.Header` 读取
- **业务错误**：回声 `fail` 返回 `codes.InvalidArgument` / `echo refused`，调用方读到同样的状态
- **优雅停机**：`gs.RunSmoke` 返回后，示例会拨号两个端口，端口未关闭则失败

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-goframe/grpc/example-basic
go run . -manual
```

终端 2：
```bash
# api：回声，带拦截器写入的响应头
grpcurl -plaintext -d '{"message":"hello"}' localhost:8001 echo.EchoService/Echo
# -> {"message":"hello"}

# 业务错误
grpcurl -plaintext -d '{"message":"fail"}' localhost:8001 echo.EchoService/Echo
# -> ERROR: Code: InvalidArgument ... echo refused

# admin：不同的 driver 与前缀
grpcurl -plaintext -d '{"message":"hello"}' localhost:8011 echo.EchoService/Echo
# -> {"message":"admin:hello"}
```

按 Ctrl+C 停止，示例随后检查两个监听端口均已关闭。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。不需要外部服务。
