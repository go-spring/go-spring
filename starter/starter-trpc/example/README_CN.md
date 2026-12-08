# starter-trpc 示例

应用自己导出 server，并通过传给 `StarterTRPC.NewServer` 的 `ServiceRegister` 注册服务。

## 功能

- **tRPC 调用**：`Greet` 往返，server 由程序化的 `trpc.Config` 构造（没有 `trpc_go.yaml`）
- **直连**：客户端通过 `ip://127.0.0.1:8000` 按地址访问 provider

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/example
go run . -manual
```

终端 2，用任意 tRPC 客户端调用 `127.0.0.1:8000` 上的
`trpc.helloworld.greet.GreetService/Greet`，响应为 `{"greeting":"Hello,<name>!"}`。

验证完成后 `Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。
