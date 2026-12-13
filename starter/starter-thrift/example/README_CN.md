# starter-thrift 示例

一个配置实例，processor 由单个 `RegisterFunc` bean 绑定。这个 bean 拿到实例名，调用
`Server.SetProcessor` 绑定应用自己的 processor——这里是生成的 `EchoServiceProcessor` 外面
套一层日志装饰器。单个 `RegisterFunc` bean 服务唯一的实例，因此条目不需要 `register-func` 键。

## 功能

- **Thrift 调用**：`Echo` 往返，请求消息原样返回
- **`RegisterFunc`**：bean 通过 `Server.SetProcessor` 绑定 processor；没有 bean 就没有 server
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
