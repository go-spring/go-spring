# starter-dubbo 重试示例

dubbo-go 默认的 **failover** cluster 会重新发起失败的调用。重试预算是客户端 option；本示例对同一个
会失败的处理器分别演示重试成功与关闭重试。

[English](README.md) | [中文](README_CN.md)

## 它教什么

**1. `retries` 是重发次数，不是尝试次数。** `retries=2` 表示最多调用三次，`retries=0` 表示只调用一次。
它是 reference 级 option，在 dial reference 时设置：

```go
svc, _ := greet.NewGreetService(cli,
    client.WithURL("127.0.0.1:20003"),
    client.WithRetries(2),   // 3 次尝试
)
```

单次调用的 `client.WithCallRetries(n)` 会覆盖它；与单次超时不同，它能穿透 Triple 的 attachment 处理
（见下文）。

**2. failover 只重试非业务错误。** 处理器返回普通 Go error 会被映射成 Triple 业务错误码
`CodeBizError`（17），failover 立即返回、不再重试。本示例的处理器在前两次返回
`triple_protocol.NewError(triple_protocol.CodeUnavailable, ...)`，这才让它们可重试：

```go
return nil, triple_protocol.NewError(triple_protocol.CodeUnavailable,
    errors.New("flaky failure"))
```

**3. 单次超时由 URL 驱动。** Triple 的 `parseAttachments` 会用 URL 上的 timeout 覆盖 invocation
attachment，因此 `client.WithCallRequestTimeout` 不能可靠地缩短单次调用。本示例不使用它，只验证重试
预算。

## 自断言覆盖什么

- `WithRetries(2)` 时，`Greet("flaky")` 成功，且服务端恰好看到 **3** 次尝试；
- 重置计数后，`WithRetries(0)` 的同一个 `flaky` 调用返回 `CodeUnavailable`，服务端恰好看到
  **1** 次尝试。

重试只能用于幂等调用——示例里的 `Greet` 是一次读操作。

## 目录

- `idl/proto`：生成的 Triple 服务
- `main.go`：计数的处理器、两个客户端与自测
- `conf/app.properties`：实例条目

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.dubbo.server.retry.addr=127.0.0.1:20003
spring.dubbo.server.retry.driver=api
spring.dubbo.server.retry.protocol=tri
spring.dubbo.global.config-file=conf/dubbogo.yaml
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-dubbo/examples/retry
go run . -manual
```

终端 2，用 `client.WithRetries(2)` dial 出的 reference 调用 `name=flaky` 的 `Greet`：服务端三次尝试后
调用成功。把同一个 reference 改成 `client.WithRetries(0)` 并重置服务，可看到第一次失败直接返回。

验证完后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言两种重试预算，最后
打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 20003 端口不再接受连接。退出码 0
表示通过。不需要任何外部服务。
