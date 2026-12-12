# starter-go-zero/zrpc TLS 示例

[English](README.md) | [中文](README_CN.md)

一个跑在 TLS 上的 go-zero zrpc server。`zrpc.RpcServerConf` 没有 TLS 字段，所以由
`OptionsFunc` 返回原生 `grpc.Creds` `ServerOption`；客户端用
`zrpc.WithTransportCredentials`。证书在启动时生成到临时目录，示例不提交私钥，也不会过期。

## 演示什么

**1. 服务端 TLS 是 `OptionsFunc` 返回的原生 `grpc.ServerOption`。** starter 只绑定 `addr`
和 `name`：

```go
gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
	return func(_ StarterGoZeroZRPC.Config, _ *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
		cert, _ := tls.LoadX509KeyPair(tlsCertFiles.serverCert, tlsCertFiles.serverKey)
		return []grpc.ServerOption{grpc.Creds(credentials.NewTLS(&tls.Config{
			Certificates: []tls.Certificate{cert},
		}))}, nil
	}
})
```

`RegisterFunc` 注册服务。

**2. 客户端 TLS 是 `zrpc.WithTransportCredentials`。** 它是 zrpc 对
`grpc.WithTransportCredentials` 的别名：

```go
cli, _ := zrpc.NewClient(
	zrpc.RpcClientConf{Endpoints: []string{"127.0.0.1:8081"}, Timeout: 2000},
	zrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{RootCAs: pool})),
)
```

**3. 各部分归属不同。** `addr` / `name` 来自 `spring.go-zero-zrpc`；证书路径和传输凭证来自
示例，因为 starter 不绑定它们：

```properties
spring.go-zero-zrpc.addr=0.0.0.0:8081
spring.go-zero-zrpc.name=greet-tls-rpc
```

**4. 不需要 protoc。** 示例用手写 `grpc.ServiceDesc` 声明服务，形状与生成代码一致，消息用
well-known 的 `wrapperspb.StringValue`。

**5. 证书是生成的，不是提交的。** `certs.go` 为 `localhost` / `127.0.0.1` 生成 CA 和服务端
证书，在 wiring 前写到全新的 `os.MkdirTemp` 目录，进程返回时删除。

## 自测试断言什么

- 带 `zrpc.WithTransportCredentials` 的 zrpc 客户端经 TLS 拿到 `"Hi, world"`；
- 不带凭证的明文 zrpc 客户端调用失败；
- 任一断言失败时应用非零退出。

## 手工验证

终端 1：

```bash
cd starter/starter-go-zero/zrpc/example-tls
go run . -manual
```

程序会打印临时证书目录。终端 2，用该路径：

```bash
CA=$(ls -dt /tmp/go-spring-go-zero-zrpc-tls-* | head -1)/ca.crt
grpcurl -cacert "$CA" -d '{"value":"world"}' 127.0.0.1:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例，示例生成证书、执行两次调用并断言结果。退出码 0 表示通过；不需要外部
服务。
