# starter-dubbo TLS 示例

一个以双向 TLS 提供服务的 Triple 实例。证书在启动时生成，因此示例不提交私钥，也不会过期。

[English](README.md) | [中文](README_CN.md)

## 它教什么

**1. TLS 是 instance option，不是 starter 的配置键。** starter 的 `Config` 只命名地址和协议，
所以由 Driver 在构建 instance 时提供 `dubbo.WithTLS`——即 REPLACE 形状的 driver：

```go
opts, _ := c.InstanceOptions()
opts = append(opts, dubbo.WithTLS(
    tls.WithCACertFile("certs/ca.crt"),   // 服务端设置后开启 mTLS
    tls.WithCertFile("certs/server.crt"),
    tls.WithKeyFile("certs/server.key"),
    tls.WithServerName("localhost"),
))
ins, _ := dubbo.NewInstance(opts...)
```

**2. `WithCACertFile` 在两端含义不同。**

| 端 | option | 含义 |
| --- | --- | --- |
| server | `WithCACertFile` | 签发**客户端**证书的 CA；设置后开启 mTLS |
| server | `WithCertFile` / `WithKeyFile` | 服务端自己的证书对 |
| client | `WithCACertFile` | 签发**服务端**证书的 CA |
| client | `WithCertFile` / `WithKeyFile` | 客户端自己的证书对，服务端索取时出示 |
| client | `WithServerName` | 用于校验服务端证书 SAN 的名字 |

**3. 单向 TLS 就是同一份配置去掉一个字段**：去掉服务端的 `WithCACertFile`，服务端就不再索取客户端
证书；去掉客户端的证书对，客户端就不出示证书。

**4. 证书是生成的，不是提交的。** `certs.go` 生成一个 CA、一对 `localhost` / `127.0.0.1` 的服务端证书
和一对客户端证书，在 `gs.RunSmoke` 启动应用前写入 `certs/`（已 gitignore）。示例里没有固定密钥。

## 自断言覆盖什么

- 出示客户端证书、并用 CA 校验服务端的客户端，能通过双向 TLS 成功调用；
- 只保留 CA、不出示客户端证书的客户端，在握手阶段被拒绝（`tls: certificate required`）。

两个客户端是独立创建的，第二个不会复用第一个已经校验过的连接。

## 目录

- `idl/proto`：生成的 Triple 服务
- `certs.go`：CA 与两对叶子证书
- `main.go`：TLS driver、处理器与自测
- `conf/app.properties`：实例条目

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.dubbo.tls.driver=dubboTLSDriver
spring.dubbo.tls.addr=127.0.0.1:20002
spring.dubbo.tls.name=greeter-tls
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-dubbo/example-tls
go run . -manual
```

终端 2，用双向 TLS 客户端调用：
```go
cli, _ := client.NewClient(
    client.WithClientURL("127.0.0.1:20002"),
    client.WithClientTLSOption(
        tls.WithCACertFile("certs/ca.crt"),
        tls.WithCertFile("certs/client.crt"),
        tls.WithKeyFile("certs/client.key"),
        tls.WithServerName("localhost"),
    ),
)
svc, _ := greet.NewGreetService(cli)
resp, _ := svc.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
// -> "Hello over mutual TLS from tls, Go-Spring!"
```

验证完后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面两个方向，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 20002 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
