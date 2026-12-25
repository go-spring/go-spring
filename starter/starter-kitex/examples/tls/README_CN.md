# starter-kitex TLS 示例

标准 thrift Kitex 服务通过 TLS 提供服务。TLS 完全归 `Server` bean：它创建 listener、套
`tls.NewListener` 并切到 gonet 传输层，再把 option 交给 `NewInstance`；客户端用同样的传输层，并提供
做 TLS 握手的 `remote.Dialer`。没有新的 starter 配置键、不用注册中心、不需要 docker。
证书在启动时生成，不提交任何私钥。

[English](README.md) | [中文](README_CN.md)

## 它讲了什么

**1. TLS 归 `Server` bean，不是 starter 配置。** Server bean 拥有 listener，所以 TLS 也归它：

```go
gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, runtime *inbound.Runtime) (*StarterKitex.Instance, error) {
    ln, _ := net.Listen("tcp", config.Addr)
    instance, _ := StarterKitex.NewInstance(config,
        server.WithTransServerFactory(gonet.NewTransServerFactory()),
        server.WithTransHandlerFactory(gonet.NewSvrTransHandlerFactory()),
        server.WithListener(tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}})),
    )
    return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}
```

**2. 传输层必须切到 gonet。** Kitex 默认的 netpoll 服务端会用 `netpoll.ConvertListener` 转换拿到的
listener，而它不会承载 TLS listener 的握手。切到 gonet 传输层后，Kitex 直接从 `tls.Listener` 上 Accept。

**3. 客户端既需要 TLS dialer，也需要 gonet 传输层。** `client.WithDialer` 接收 `remote.Dialer`，其
`DialTimeout` 用生成的 CA 与 `ServerName` `localhost` 打开 `tls.Conn`：

```go
client.WithTransHandlerFactory(gonet.NewCliTransHandlerFactory()),
client.WithDialer(remote.SynthesizedDialer{DialFunc: func(network, address string, timeout time.Duration) (net.Conn, error) {
    conn, err := tls.DialWithDialer(&net.Dialer{Timeout: timeout}, network, address, cfg)
    if err != nil {
        return nil, err
    }
    return newTLSConn(conn), nil
}}),
```

gonet 传输扩展要求连接实现它自己的缓冲读写接口。gonet 自带的 dialer 会这样包装 net.Conn，但该包装类型
未导出，而 TLS dialer 必须交回自己创建的 `tls.Conn`，因此示例用公开的 `bufiox` 构造器提供了很小的
`tlsConn` 包装。

**4. 明文客户端在握手阶段被拒绝。** 服务端的 TLS reader 无法把 thrift 字节解析成 ClientHello，于是关闭
连接；客户端调用失败而不是成功。

**5. 证书是生成的，不是提交的。** `smoke/certs` 生成 CA 和为 `localhost` / `127.0.0.1` 签发的服务端证书对，
在应用启动前写入 `certs/`（已 gitignore）。

## 自测断言了什么

- 信任生成 CA、校验 `localhost` 的 TLS 客户端完成一次 Echo 往返；
- 明文客户端调用同一地址时握手失败，而不是成功。

## 目录

- `idl/echo.thrift`：服务定义
- `kitex_gen/`：生成的桩代码
- `smoke/certs`（共享包）：证书权威与服务端证书对
- `main.go`：`Server` bean、handler 与自测
- `conf/app.properties`：server 的 addr 与 name

## 手动测试

终端 1 启动服务并保持运行：

```bash
cd starter/starter-kitex/examples/tls
go run . -manual
```

服务监听 `127.0.0.1:8891`。Kitex 客户端必须使用 gonet 传输层和 TLS dialer，信任 `certs/ca.crt`、
`ServerName` 为 `localhost`；`certs/` 下有 CA 与服务端证书对。

验证完毕后按 `Ctrl+C` 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例；示例自断言 TLS 往返与明文客户端被拒，失败时非零退出。
不需要任何外部服务。
