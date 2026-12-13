# starter-goframe/grpc 命名发现示例（etcd）

两个 gRPC 实例把同一个服务名注册进 etcd。客户端只按服务名请求，不关心地址，两个已注册实例都能
被命中。

[English](README.md) | [中文](README_CN.md)

## 演示什么

**1. 注册表必须在 server 构造之前就绪。** `grpcx.Server.New` 在构建 server 时会快照
`gsvc.GetRegistry()`，所以示例在 `init` 里安装 etcd 注册表：

```go
registry := etcd.New(etcdAddr())
gsvc.SetRegistry(registry)
grpcx.Resolver.Register(registry)
```

第二次调用不是多余的：`grpcx` 的 gRPC resolver builder 在包初始化时用当时的注册表（空）注册过，
无法按名解析。`Resolver.Register` 会用 etcd 注册表重新注册 builder（并再次调用 `gsvc.SetRegistry`）。

**2. 两个实例配置同一个 `name`。** 对 gRPC 而言，`spring.goframe-grpc.<instance>.name` 就是注册到
`gsvc` 的服务名，只有监听地址不同：

```properties
spring.goframe-grpc.instance-a.addr=127.0.0.1:8101
spring.goframe-grpc.instance-a.name=goframe-grpc-naming
spring.goframe-grpc.instance-b.addr=127.0.0.1:8102
spring.goframe-grpc.instance-b.name=goframe-grpc-naming
```

每个注册端点各占一个 etcd key，所以同名两实例可以共存：

```text
/service/default/default/goframe-grpc-naming/latest/127.0.0.1:8101
/service/default/default/goframe-grpc-naming/latest/127.0.0.1:8102
```

**3. 客户端按名解析。** `grpcx.Client.NewGrpcClientConn(serviceName)` 把服务名变成 `gsvc://` target，
通过已安装的注册表解析。默认负载均衡是轮询，因此反复调用会命中两个实例。

单个 `RegisterFunc` 拿到 gs 条目名（`instance-a` / `instance-b`）并写进每个响应，调用方据此
证明是哪个实例应答的。

## 目录

- `main.go`：注册表设置、按实例名派发的单个 `RegisterFunc`、回声服务与断言
- `conf/app.properties`：两个条目，`name` 相同、`addr` 不同
- `docker-compose.yml`：只有 etcd；示例跑在宿主机
- `check.sh`：启动 etcd，运行自断言示例，最后清理 etcd

## 手动验证

终端 1：
```bash
docker compose up -d etcd
cd starter/starter-goframe/grpc/example-naming-etcd
go run . -manual
```

终端 2，查看注册表并直接调用两个地址：
```bash
etcdctl --endpoints=127.0.0.1:2379 get /service --prefix --keys-only
# /service/default/default/goframe-grpc-naming/latest/127.0.0.1:8101
# /service/default/default/goframe-grpc-naming/latest/127.0.0.1:8102

grpcurl -plaintext -d '{"message":"hello"}' 127.0.0.1:8101 echo.EchoService/Echo
# {"message":"instance-a:hello"}
grpcurl -plaintext -d '{"message":"hello"}' 127.0.0.1:8102 echo.EchoService/Echo
# {"message":"instance-b:hello"}
```

按 Ctrl+C 停止，两个实例都会反注册。

## 冒烟测试

```bash
./check.sh
```

需要 docker。脚本启动 etcd、等待健康检查通过，然后运行示例，断言：

1. 注册表中该服务名恰好有两个端点；
2. 按名调用的客户端两个实例 `instance-a` 与 `instance-b` 都命中；
3. 优雅停机后注册表不再列出该服务的任何端点；
4. 两个监听端口都已关闭。

退出码 0 表示通过；没有 docker 时脚本跳过。

## 需要知道的边界

- **迟到的注册表对 server 不可见。** 快照发生在 `grpcx.Server.New`；server 构建完再设置注册表
  不会生效。
- **注册发生在监听就绪之后。** `grpcx` 在 `Start` 绑定并开始服务时注册，`Stop` 在
  `GracefulStop` 之前同步反注册。这正是停机可以作为反注册断言的原因。
- **本示例把 etcd 模块固定在 3.5.9。** etcd registry 要求 `client/v3` v3.5.17，而本地模块缓存
  没有该版本；`replace` 块改用缓存中的 3.5.9 模块，它与 3.5.17 服务端线上兼容。等固定版本可用
  后可以删除这些 replace。
