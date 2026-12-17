# starter-go-zero/zrpc 流式示例

[English](README.md) | [中文](README_CN.md)

手写一个 `grpc.ServiceDesc`，包含 server streaming 方法（`Count`）与 client
streaming 方法（`Sum`），通过应用的 `Driver` 注册。客户端直接使用
`grpc.ClientConn.NewStream`，不需要生成桩代码。

流式能力不需要 starter 特殊支持。原生 `conf/numbers.yaml` 负责 health 与
timeout；`Driver` 注册服务；客户端驱动两种流模式并断言有序响应与干净的
`io.EOF`。

## 自断言内容

- server streaming `Count(5)` 按序返回 `1..5` 并正常关闭；
- client streaming `Sum(1..10)` 返回 `55`，下一次接收为 `io.EOF`。

## 配置

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.driver=api
spring.go-zero-zrpc.config-file=conf/numbers.yaml
```

## 冒烟测试

```bash
./check.sh
```

无需外部服务。
