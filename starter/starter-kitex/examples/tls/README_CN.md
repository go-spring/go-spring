# starter-kitex TLS 示例

标准 thrift Kitex 服务通过 TLS 提供服务。服务端的 TLS 是一个配置键：`spring.kitex.tls` 块让 `NewInstance`
拿到 `tls.Listener` 并切到 gonet 传输层，`Server` bean 只注册服务。客户端用同样的传输层，并提供做 TLS 握手的
`remote.Dialer`。不用注册中心、不需要 docker。证书在启动时生成，不提交任何私钥。

[English](README.md) | [中文](README_CN.md)

## 它讲了什么

**1. 服务端的 TLS 是三个配置键。** `conf/app.properties` 打开配置块并指向生成的证书对。`Server` bean 和 basic
示例的一样，一个 option 都不加：

```properties
spring.kitex.tls.enabled=true
spring.kitex.tls.cert-file=certs/server.crt
spring.kitex.tls.key-file=certs/server.key
```

**2. 两侧的传输层都是 gonet。** Kitex 默认的 netpoll 服务端直接读 socket 的 fd，看不到 TLS 层。配置块打开后，
`NewInstance` 把服务端切到 gonet 传输层，由它直接从 `tls.Listener` 上 Accept。客户端要自己选 gonet。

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
- `conf/app.properties`：server 的 addr、name 与 `tls` 块

## 手动测试

终端 1 启动服务并保持运行：

```bash
cd starter/starter-kitex/examples/tls
go run . -manual
```

服务监听 `127.0.0.1:8888`。Kitex 客户端必须使用 gonet 传输层和 TLS dialer，信任 `certs/ca.crt`、
`ServerName` 为 `localhost`；`certs/` 下有 CA 与服务端证书对。

验证完毕后按 `Ctrl+C` 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例；示例自断言 TLS 往返与明文客户端被拒，失败时非零退出。
不需要任何外部服务。
