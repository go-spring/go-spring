# starter-goframe/grpc 示例

一个进程里跑两个 goframe gRPC 实例，由一个 `RegisterFunc` bean 服务。这个 bean 拿到实例名，
在 `Server.GRPC()` 上注册服务；starter 构建 `grpcx` server 并拥有监听。因为同一个 bean 服务
两个条目，两个条目都不需要 `register-func` 键。

## 功能

- **两个实例**：`api` 在 `:8001`，`admin` 在 `:8011`，各自有自己的 `addr` 与 `name`
- **一个 `RegisterFunc`、按名派发**：bean 给 `admin` 实例的回声加 `admin:` 前缀，`api`
  实例不加前缀
- **服务注册**：`echo.RegisterEchoServiceServer` 挂在 `Server.GRPC()` 上——与原生 gRPC server
  暴露的是同一个 registrar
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
# api：回声
grpcurl -plaintext -d '{"message":"hello"}' localhost:8001 echo.EchoService/Echo
# -> {"message":"hello"}

# 业务错误
grpcurl -plaintext -d '{"message":"fail"}' localhost:8001 echo.EchoService/Echo
# -> ERROR: Code: InvalidArgument ... echo refused

# admin：不同地址，按名派发的前缀
grpcurl -plaintext -d '{"message":"hello"}' localhost:8011 echo.EchoService/Echo
# -> {"message":"admin:hello"}
```

按 Ctrl+C 停止，示例随后检查两个监听端口均已关闭。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。不需要外部服务。
