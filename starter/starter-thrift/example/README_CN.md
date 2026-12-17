# starter-thrift 示例

一个配置实例，由应用的 `Driver` bean 装配：它调内建的 `DefaultDriver` 拿到标准装配，再调用
`Server.SetProcessor` 绑定应用自己的 processor——这里是生成的 `EchoServiceProcessor` 外面
套一层日志装饰器。条目用 `driver=api` 指名这个 bean；落在内建默认上的 server 不绑 processor、拒绝服务。

## 功能

- **Thrift 调用**：`Echo` 往返，请求消息原样返回
- **`Driver`**：bean 在 `DefaultDriver` 之上构建，通过 `Server.SetProcessor` 绑定 processor；starter 自己什么都不绑
- **Processor 装饰器**：应用自己的 `loggingProcessor` 每次 RPC 计数一次
- **线上设置**：compact 协议 + framed 传输，客户端保持一致

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-thrift/example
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
