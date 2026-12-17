# starter-echo Example

[English](README.md) | [中文](README_CN.md)

一个跑在双向 TLS 上的 Echo server。证书在启动时生成（`certs.go`），所以不提交任何密钥，也不会过期。
TLS 就是普通的 starter 配置——实例的 `spring.echo.tls.tls` 块——`Driver` 里一行 TLS 代码都没有。

## 验证

`check.sh` 在进程内运行示例：一个由 `spring.echo.tls` 构建、配了 `cert-file`、`key-file`、`ca-file`
的 server，以及三个客户端。断言覆盖带客户端证书的客户端拿到 `200`、不带证书的在握手阶段被拒、
明文请求到不了路由；最后确认监听端口已释放。

## 功能

- **TLS 即配置**：`tls.enabled`、`tls.cert-file`、`tls.key-file` 把实例变成 HTTPS server；`Driver`
  只挂路由
- **双向 TLS**：`tls.ca-file` 让 server 要求并校验客户端证书
- **不带客户端证书**：握手被拒（`certificate required`），不会有任何响应
- **明文**：对 TLS 端口发 `http://` 请求到不了路由；Go 的 HTTP server 能识别它，并回
  `400 Client sent an HTTP request to an HTTPS server.`
- **启动时生成证书**：一个 CA、一个给 `127.0.0.1` 的服务端叶子证书、一个客户端叶子证书，写在
  `certs/` 下（已 gitignore），示例不携带任何私钥

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.echo.tls.addr=127.0.0.1:18444
spring.echo.tls.driver=api
spring.echo.tls.tls.enabled=true
spring.echo.tls.tls.cert-file=certs/server.crt
spring.echo.tls.tls.key-file=certs/server.key
spring.echo.tls.tls.ca-file=certs/ca.crt
```

## 手动测试

终端 1，启动服务并保持运行（会先生成 `certs/`）：
```bash
cd starter/starter-echo/examples/tls
go run . -manual
```

终端 2，用生成的客户端证书调用：
```bash
curl --cacert certs/ca.crt --cert certs/client.crt --key certs/client.key \
  https://127.0.0.1:18444/ping
# -> pong

# 不带客户端证书时握手被拒。
curl --cacert certs/ca.crt https://127.0.0.1:18444/ping
# -> curl: (56) OpenSSL SSL_read: certificate required
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 18444 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
