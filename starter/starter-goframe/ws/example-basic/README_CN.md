# starter-goframe/ws 示例

一个 goframe WebSocket 实例。它由 `spring.goframe-ws.api.driver` 键所指定的 `Driver` bean
装配，starter 本身不绑定任何路由。

## 功能

- **自定义 Driver**：`apiDriver` 内嵌 `DefaultDriver`，在 `Server.WS()` 上绑定 `/echo`
- **消息往返**：同一连接上连续发送两个文本帧，按顺序原样返回
- **优雅停机**：goframe server 通过 Go-Spring 生命周期关停

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-goframe/ws/example-basic
go run . -manual
```

终端 2：
```bash
websocat ws://127.0.0.1:8002/echo
# 输入 ping 收到 ping；输入 pong 收到 pong
```

验证完成后按 Ctrl+C 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。不需要外部服务。
