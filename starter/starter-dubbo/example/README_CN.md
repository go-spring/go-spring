# starter-dubbo Example

应用自己导出 server，并通过传给 `StarterDubbo.NewServer` 的 `ServiceRegister` 注册服务。
示例不依赖注册中心：冒烟客户端直接直连 `127.0.0.1:20000`。

## 功能

- **RPC 调用**：客户端通过 Triple 协议调用 `Greet` 方法并校验响应
- **服务注册**：在应用的 `ServiceRegister` 里调用 `greet.RegisterGreetServiceHandler`

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter-dubbo/example
go run . -manual
```

终端 2，用直连客户端调用：
```go
cli, _ := client.NewClient(client.WithClientURL("127.0.0.1:20000"))
svc, _ := greet.NewGreetService(cli)
resp, _ := svc.Greet(ctx, &greet.GreetRequest{Name: "Hello, Dubbo-Go!"}) // -> "Hello, Dubbo-Go!"
```

验证完后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行 example 并等待自测完成，退出码 0 表示通过。
