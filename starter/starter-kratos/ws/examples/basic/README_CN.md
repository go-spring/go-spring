# starter-kratos/ws basic 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

一个配置好的 kratos-transport WebSocket server。必填的 `RegisterFunc` 拿到活的 `Server`，通过 `s.WS()` 绑定消息 handler。帧为对称二进制：`<4 字节小端 uint32 消息类型><JSON payload>`。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-ws.api.addr=127.0.0.1:18301
spring.kratos-ws.api.path=/ws
spring.kratos-ws.api.name=kratos-ws-basic
spring.kratos-ws.api.register-func=apiRegister
```

## 手动验证

```bash
websocat ws://127.0.0.1:18301/ws   # 发送 framed message
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

在 18301 构建并运行；自测连接 `/ws`，发送一帧并检查回复。要求 `SMOKE OK` 且端口释放。
