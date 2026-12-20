# starter-goframe/http TLS

[English](README.md) | [中文](README_CN.md)

TLS 是 goframe 原生代码，因此开在 `Instance.HTTP` 上，也就是 `Server` bean 用
`NewInstance` 装配出来的服务端。starter 只绑定地址。

## 展示内容

**1. EnableHTTPS 就是接缝。** `Server` bean 调用
`instance.HTTP.EnableHTTPS(cert, key, tlsConfig)`；ghttp 在 Start 时把配置的地址移到
HTTPS 监听器，并去掉明文监听器。

**2. 证书在启动时生成。** `smoke/certs` 写出 CA、服务端证书对以及一个无关的 rogue
CA。不提交私钥，也不会过期。

**3. 自测覆盖三种结果。** 信任示例 CA 的客户端成功；明文请求被拒
（`400 ... HTTPS server`）；信任错误 CA 的客户端证书校验失败。最后再发一次可信
请求，证明服务端仍正常。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-http.api.addr=127.0.0.1:18443
spring.goframe-http.api.name=goframe-http-tls
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
curl --cacert certs/ca.crt https://127.0.0.1:18443/hello
curl -i http://127.0.0.1:18443/hello        # 被拒
curl --cacert certs/rogue-ca.crt https://127.0.0.1:18443/hello   # 握手失败
```

## 冒烟测试

```bash
./check.sh
```

示例自断言可信、明文与错误 CA 三种场景，打印 `SMOKE OK`；脚本检查该标记以及
SIGTERM 优雅停机。无需外部服务。
