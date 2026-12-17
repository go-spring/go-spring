# starter-goframe/WebSocket Basic

[English](README.md) | [中文](README_CN.md)

一个 WebSocket 服务端，应用通过 `Driver` 在原生 `*ghttp.Server` 上挂载
回显路由。

## 展示内容

**1. `Server.WS()` 是原生服务端。** 它与 http 兄弟使用的是同一个
`*ghttp.Server`，只是通过 ws 键族访问。

**2. Driver 拥有升级逻辑。** `BindHandler("/echo", ...)` 调用
`r.WebSocket()` 并回显帧，直到对端断开。

**3. 连接保持打开。** 同一条连接往返两帧，证明处理器持续读取而不是只回一次。

**4. 停机释放监听器。** 示例断言容器停止后端口已关闭。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-ws.api.addr=:18002
spring.goframe-ws.api.driver=api
spring.goframe-ws.api.name=goframe-ws-example
```

`name` 与 http 子包共享：两者都构建 `*ghttp.Server`，因此它必须在进程内所有
goframe HTTP 服务端中唯一。

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
websocat ws://127.0.0.1:18002/echo
# 输入：ping <回车>  -> ping
```

## 冒烟测试

```bash
./check.sh
```

示例用真实 WebSocket 客户端往返两帧，打印 `SMOKE OK`；脚本检查该标记以及
SIGTERM 优雅停机。无需外部服务。
