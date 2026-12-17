# starter-goframe/gRPC TLS

[English](README.md) | [中文](README_CN.md)

gRPC 凭据是原生的 `grpc.ServerOption`，因此属于 `Driver`，而不是 starter 的
配置键。

## 展示内容

**1. Driver 是构造接缝。** 该钩子加载生成的服务端证书并返回
`grpc.Creds(credentials.NewTLS(...))`。它在服务端构造时运行，此时 `main` 已写好
证书。

**2. 证书在启动时生成。** `certs.go` 写出 CA、服务端证书对以及无关的 rogue CA；
不提交私钥，也不会过期。

**3. 自测覆盖两侧。** 信任示例 CA 的客户端成功；明文客户端无法调用 TLS 监听器；
最后再发一次 TLS 调用，证明被拒尝试没有破坏服务端。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-grpc.api.addr=127.0.0.1:18444
spring.goframe-grpc.api.driver=api
spring.goframe-grpc.api.name=goframe-grpc-tls
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
grpcurl -cacert certs/ca.crt -d '{"value":"world"}' \
  127.0.0.1:18444 example.v1.Greeter/Greet
```

## 冒烟测试

```bash
./check.sh
```

示例自断言 TLS 调用与被拒的明文调用，打印 `SMOKE OK`；脚本检查该标记以及
SIGTERM 优雅停机。无需外部服务。
