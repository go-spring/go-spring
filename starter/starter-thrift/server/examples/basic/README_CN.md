# starter-thrift 示例

[English](README.md) | [中文](README_CN.md)

一个配置实例，由应用的 `Server` bean 装配：它调 `NewInstance` 拿到标准装配，再把
`Instance.Processor` 设成应用自己的——这里是生成的 `EchoServiceProcessor` 外面套一层日志装饰器。
没有与自己同名 `Server` bean 的条目会构造失败，没绑 processor 的实例则拒绝服务。

## 功能

- **Thrift 调用**：`Echo` 往返，请求消息原样返回
- **`Server`**：bean 在 `NewInstance` 之上构建，通过 `Instance.Processor` 绑定 processor；starter 自己什么都不绑
- **Bean 与条目同名**：`spring.thrift.api` 由名为 `api` 的 `Server` bean 服务
- **Processor 装饰器**：应用自己的 `loggingProcessor` 每次 RPC 计数一次
- **线上设置**：compact 协议 + framed 传输，客户端保持一致

## 配置

`conf/app.properties`：

```properties
spring.thrift.api.addr=127.0.0.1:9292
spring.thrift.api.protocol=compact
spring.thrift.api.transport=framed
```

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-thrift/server/examples/basic
go run . -manual
```

终端 2，用任意 Thrift 客户端以 compact 协议、framed 传输访问 `localhost:9292` 的
`EchoService::echo` 方法。

验证完成后 `Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。
