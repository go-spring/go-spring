# starter-go-zero/rest TLS 示例

[English](README.md) | [中文](README_CN.md)

一个跑在 HTTPS 上的 go-zero REST server。`rest.RestConf` 没有 starter 键，所以由应用的
`OptionsFunc` 在构造原生 server 之前设置 `CertFile` / `KeyFile`。任一文件存在时 go-zero 的
engine 就切到 HTTPS。证书在启动时生成到临时目录，示例不提交私钥，也不会过期。

## 演示什么

**1. TLS 是 `OptionsFunc` 设置的原生 `RestConf` 字段。** starter 只绑定 `addr` 和 `name`：

```go
gs.Provide(func() StarterGoZeroREST.OptionsFunc {
	return func(_ StarterGoZeroREST.Config, conf *rest.RestConf) error {
		conf.CertFile = tlsCertFiles.serverCert
		conf.KeyFile = tlsCertFiles.serverKey
		return nil
	}
})
```

`go-zero/rest/engine.go` 在 `engine.start` 检查这两个字段：都为空时调 `StartHttp`，否则调
`StartHttps` / `ListenAndServeTLS`。

**2. 各部分归属不同。** `addr` / `name` 来自 `spring.go-zero-rest`；证书路径来自示例，因为
go-zero 的原生配置没有对应的 starter 绑定：

```properties
spring.go-zero-rest.addr=0.0.0.0:8888
spring.go-zero-rest.name=greet-tls
```

**3. 证书是生成的，不是提交的。** `certs.go` 为 `localhost` / `127.0.0.1` 生成 CA 和服务端
证书，在 wiring 前写到全新的 `os.MkdirTemp` 目录，进程返回时删除。示例里没有固定密钥。

**4. 明文客户端被拒。** HTTPS 监听器对普通 HTTP 请求返回 `400`（"client sent an HTTP request
to an HTTPS server"），路由永远不会到达。自测试把 200 视为失败。

## 自测试断言什么

- 信任生成 CA 的 HTTPS 客户端拿到 `{"message":"Hi, world"}`；
- 同一端口上的普通 `http://` 请求不成功（传输错误或非 200）；
- 任一断言失败时应用非零退出。

## 手工验证

终端 1：

```bash
cd starter/starter-go-zero/rest/example-tls
go run . -manual
```

程序会打印临时证书目录。终端 2，用该路径：

```bash
CA=$(ls -dt /tmp/go-spring-go-zero-rest-tls-* | head -1)/ca.crt
curl --cacert "$CA" 'https://127.0.0.1:8888/greet?name=world'
# -> {"message":"Hi, world"}

curl -i 'http://127.0.0.1:8888/greet?name=world'
# -> HTTP/1.1 400 Bad Request ... Client sent an HTTP request to an HTTPS server.
```

按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例，示例生成证书、执行两次调用并断言结果。退出码 0 表示通过；不需要外部
服务。
