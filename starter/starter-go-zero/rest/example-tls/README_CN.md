# starter-go-zero/rest TLS 示例

[English](README.md) | [中文](README_CN.md)

一个跑在 HTTPS 上的 go-zero REST server。`rest.RestConf` 没有对应的 starter 键，所以 `Driver`
走替换式：自己设置 `CertFile` / `KeyFile` 再构建原生 server。只要设置了任一文件，go-zero 的
engine 就切换到 HTTPS。证书在启动时生成到临时目录，示例不提交任何私钥，也不会过期。

## 它讲了什么

**1. TLS 是原生 `RestConf` 字段。** starter 只绑定 `addr`、`name` 和 `driver`。需要 TLS 的
Driver 走替换式：

```go
rc, _ := c.RestConf()
rc.CertFile = tlsCertFiles.serverCert
rc.KeyFile = tlsCertFiles.serverKey
svr := rest.MustNewServer(rc)
return StarterGoZeroREST.NewServer(c, svr), nil
```

`go-zero/rest/engine.go` 的 `engine.start` 检查这两个字段：都为空走 `StartHttp`，否则走
`StartHttps` / `ListenAndServeTLS`。

**2. 各部分的归属不同。** `addr` / `name` 来自 `spring.go-zero-rest.<name>`；证书路径来自示例
自己，因为 go-zero 的原生配置没有 starter 绑定：

```properties
spring.go-zero-rest.api.driver=tlsDriver
spring.go-zero-rest.api.addr=0.0.0.0:8888
spring.go-zero-rest.api.name=greet-tls
```

**3. 证书是生成出来的，不是提交的。** `certs.go` 生成一个 CA 和一张覆盖
`localhost` / `127.0.0.1` 的服务端证书，在装配开始前写入一个新的 `os.MkdirTemp` 目录，进程
返回时删除该目录。示例里没有任何固定密钥。

**4. 明文客户端会被拒绝。** HTTPS 监听器对明文 HTTP 请求回 `400`（“client sent an HTTP
request to an HTTPS server”），路由根本不会被执行。自测把“返回 200”当作失败。

## 自测断言了什么

- 信任生成 CA 的 HTTPS 客户端拿到 `{"message":"Hi, world"}`；
- 对同一端口的明文 `http://` 请求不成功（传输错误或非 200）；
- 任一断言失败，应用以非零码退出。

## 手动测试

终端 1 启动服务并保持运行：

```bash
cd starter/starter-go-zero/rest/example-tls
go run . -manual
```

程序会打印临时证书目录。终端 2 用该路径：

```bash
CA=$(ls -dt /tmp/go-spring-go-zero-rest-tls-* | head -1)/ca.crt
curl --cacert "$CA" 'https://127.0.0.1:8888/greet?name=world'
# -> {"message":"Hi, world"}

curl -i 'http://127.0.0.1:8888/greet?name=world'
# -> HTTP/1.1 400 Bad Request ... Client sent an HTTP request to an HTTPS server.
```

验证完毕后按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例；示例生成证书、发起两次请求并断言结果。退出码 0 表示通过；不需要
任何外部服务。
