# starter-go-zero/rest TLS 示例

[English](README.md) | [中文](README_CN.md)

一个走 HTTPS 的 go-zero REST server。TLS 是原生 `RestConf` 字段，因此放在
`conf/api.yaml`；starter 不为它增加 key，也没有代码钩子。证书在 wiring 前
生成到 `certs/`，既不提交密钥，也不会过期。

## 讲了什么

**1. TLS 就是原生配置。** `CertFile` 与 `KeyFile` 一旦设置，go-zero 的 engine
就切换到 HTTPS，所以它们写在 go-zero 自己 `main` 会写的位置：

```yaml
Name: greet-tls
Mode: dev
Host: 127.0.0.1
Port: 8888
CertFile: certs/server.crt
KeyFile: certs/server.key
```

**2. 证书是生成出来的，不是提交的。** `certs.go` 在 `gs.RunSmoke` 装配容器前，
把 CA 和 `localhost`/`127.0.0.1` 的 server 证书生成到 `certs/`。该目录被
gitignore，每次运行重新生成。

**3. 明文客户端被拒绝。** HTTPS listener 对普通 HTTP 请求返回 `400`
（"client sent an HTTP request to an HTTPS server"），路由不会被执行。若返回
200 才是失败。

## 配置

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.driver=api
spring.go-zero-rest.config-file=conf/api.yaml
```

## 手动验证

终端 1：

```bash
cd starter/starter-go-zero/rest/examples/tls
go run . -manual
```

终端 2，使用生成的 CA：

```bash
curl --cacert certs/ca.crt 'https://127.0.0.1:8888/greet?name=world'
curl -i 'http://127.0.0.1:8888/greet?name=world'
```

`https` 返回 `{"message":"Hi, world"}`，明文请求返回 400。按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例：生成证书、发起两种请求、断言结果并打印
`SMOKE OK`。无需外部服务。
