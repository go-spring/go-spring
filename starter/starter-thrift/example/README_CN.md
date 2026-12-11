# starter-thrift 示例

一个配置实例，由 `driver` 键指定的 `Driver` bean 装配。starter 不绑定 processor，所以由 driver 绑定：
生成的 processor 外面套一层应用自己的日志装饰器。

## 功能

- **Thrift 调用**：`Echo` 往返，请求消息原样返回
- **Processor 装饰器**：应用自己的 `loggingProcessor` 每次 RPC 计数一次
- **线上设置**：compact 协议 + framed 传输，客户端保持一致

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/example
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
