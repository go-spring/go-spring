# starter-go-zero/zrpc TLS 示例

[English](README.md) | [中文](README_CN.md)

在 zrpc 里 TLS 不是 `RpcServerConf` 字段，而是 `grpc.Creds` server option，
因此由 starter 的原生选项入口 `Driver` 提供；配置文件的其余部分仍归
原生文件：

```go
// options is the native option list the server is built with.
func (apiDriver) options(c StarterGoZeroZRPC.Config) ([]grpc.ServerOption, error) {
	cert, err := tls.LoadX509KeyPair(serverCert, serverKey)
	if err != nil {
		return nil, err
	}
	return []grpc.ServerOption{grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
	}))}, nil
}
```

证书在 wiring 前生成，不提交任何密钥。客户端用
`zrpc.WithTransportCredentials` 并信任生成的 CA；明文客户端被拒绝。

## 自断言内容

- 信任生成 CA 的 TLS 客户端得到 `Hi, world`；
- 明文 zrpc 客户端无法调用 TLS listener；
- 任一失败进程都以非零退出。

## 冒烟测试

```bash
./check.sh
```

无需外部服务。
