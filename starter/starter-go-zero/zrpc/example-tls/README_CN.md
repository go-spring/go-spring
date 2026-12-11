# starter-go-zero/zrpc TLS 示例

[English](README.md) | [中文](README_CN.md)

一个跑在 TLS 上的 go-zero zrpc server。`zrpc.RpcServerConf` 没有 TLS 字段，所以 `Driver` 通过
`RpcServer.AddOptions` 加上原生 `grpc.Creds` `ServerOption`；客户端用
`zrpc.WithTransportCredentials`。证书在启动时生成到临时目录，示例不提交任何私钥，也不会过期。

## 它讲了什么

**1. 服务端 TLS 是原生 `grpc.ServerOption`。** starter 只绑定 `addr`、`name` 和 `driver`。
需要 TLS 的 Driver 走替换式：拿着 register 回调建 server，然后在 starter 启动它之前加 option：

```go
cert, _ := tls.LoadX509KeyPair(tlsCertFiles.serverCert, tlsCertFiles.serverKey)
svr := zrpc.MustNewServer(c.RpcServerConf(), func(s *grpc.Server) {
	s.RegisterService(&greeterServiceDesc, &greetingService{})
})
svr.AddOptions(grpc.Creds(credentials.NewTLS(&tls.Config{
	Certificates: []tls.Certificate{cert},
})))
return StarterGoZeroZRPC.NewServer(c, svr), nil
```

**2. 客户端 TLS 用 `zrpc.WithTransportCredentials`。** 它是 zrpc 的别名，最终落到
`grpc.WithTransportCredentials`：

```go
cli, _ := zrpc.NewClient(
	zrpc.RpcClientConf{Endpoints: []string{"127.0.0.1:8081"}, Timeout: 2000},
	zrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{RootCAs: pool})),
)
```

**3. 各部分的归属不同。** `addr` / `name` 来自 `spring.go-zero-zrpc.<name>`；证书路径和传输凭证
归示例自己，因为 starter 不绑定它们：

```properties
spring.go-zero-zrpc.api.driver=tlsDriver
spring.go-zero-zrpc.api.addr=0.0.0.0:8081
spring.go-zero-zrpc.api.name=greet-tls-rpc
```

**4. 没有 protoc 步骤。** 示例用手写的 `grpc.ServiceDesc` 声明服务——和生成代码同一形状——消息
用 well-known 的 `wrapperspb.StringValue`。

**5. 证书是生成出来的，不是提交的。** `certs.go` 生成一个 CA 和一张覆盖
`localhost` / `127.0.0.1` 的服务端证书，在装配开始前写入一个新的 `os.MkdirTemp` 目录，进程
返回时删除该目录。

## 自测断言了什么

- 带 `zrpc.WithTransportCredentials` 的 zrpc 客户端通过 TLS 拿到 `"Hi, world"`；
- 不带凭证的明文 zrpc 客户端调用失败；
- 任一断言失败，应用以非零码退出。

## 手动测试

终端 1 启动服务并保持运行：

```bash
cd starter/starter-go-zero/zrpc/example-tls
go run . -manual
```

程序会打印临时证书目录。终端 2 用该路径：

```bash
CA=$(ls -dt /tmp/go-spring-go-zero-zrpc-tls-* | head -1)/ca.crt
grpcurl -cacert "$CA" -d '{"value":"world"}' 127.0.0.1:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

验证完毕后按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例；示例生成证书、发起两次调用并断言结果。退出码 0 表示通过；不需要
任何外部服务。
