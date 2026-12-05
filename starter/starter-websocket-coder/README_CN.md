# starter-websocket-coder

[English](README.md) | [中文](README_CN.md)

`starter-websocket-coder` 提供框架中立的 WebSocket 升级能力
（`go-spring.org/cloud/websocket.Upgrader`），由
[coder/websocket](https://github.com/coder/websocket) 实现。业务代码只依赖能力接口，
换实现只改配置。

它**不拥有** HTTP server 和监听端口：WebSocket 连接本质是一次 HTTP `Upgrade`，把路由挂到
应用已有的 HTTP server 上即可。

## 安装

```bash
go get go-spring.org/starter-websocket-coder
```

## 快速开始

### 1. 引入包

空导入即可——`init()` 会为每个 `backend=coder` 的 `spring.websocket.<name>`
条目注册一个能力 bean：

```go
import _ "go-spring.org/starter-websocket-coder"
```

### 2. 配置实例

```properties
spring.websocket.ws.backend=coder
spring.websocket.ws.subprotocols=echo.v1
spring.websocket.ws.insecure-skip-verify=false
spring.websocket.ws.origin-patterns=chat.example.com
spring.websocket.ws.compression-mode=0
spring.websocket.ws.compression-threshold=0
```

### 3. 把 WebSocket 路由挂到 HTTP server

```go
import (
    "context"
    capws "go-spring.org/cloud/websocket"
)

gs.Provide(func(c *Controller, upgrader capws.Upgrader) *gs.HttpServeMux {
    mux := http.NewServeMux()
    mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
        conn, err := upgrader.Upgrade(w, r)
        if err != nil {
            return
        }
        c.Echo(r.Context(), conn)
    })
    return &gs.HttpServeMux{Handler: mux}
})

func (c *Controller) Echo(ctx context.Context, conn capws.Conn) {
    defer conn.Close()
    for {
        mt, msg, err := conn.Read(ctx)
        if err != nil {
            return
        }
        if err := conn.Write(ctx, mt, msg); err != nil {
            return
        }
    }
}
```

WebSocket 连接是长连接，需关闭 HTTP server 的读写超时，避免中途被切断：

```properties
spring.http.server.read-timeout=0
spring.http.server.write-timeout=0
spring.http.server.idle-timeout=0
```

## 原生选项（逃生口）

coder/websocket 没有 `Upgrader` 对象：服务端升级是自由函数
`websocket.Accept(w, r, *AcceptOptions)`。因此每个实例还会以同名注册原始
`*websocket.AcceptOptions`，用于能力接口未建模的 coder 私有调优。

## 配置项

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `backend` | （必填） | 必须为 `coder`，选择本实现。 |
| `subprotocols` | `` | 通告的子协议。 |
| `insecure-skip-verify` | `false` | 跳过库的 Origin 校验（仅测试用）。 |
| `origin-patterns` | `` | 允许的 Origin 模式。 |
| `compression-mode` | `0` | coder 的压缩模式。 |
| `compression-threshold` | `0` | 触发压缩的最小载荷。 |

## 核心功能

[example](example/main.go) 演示三项端到端能力，均由进程内 `runTest` 客户端断言：

* **文本 echo（`/echo`）**——通过能力接口升级，并用 `conn.Read(ctx)` /
  `conn.Write(ctx, mt, msg)` 回显。
* **JSON echo（`/json`）**——同一能力接口 + `encoding/json`。
* **HTTP 中间件守卫（`/guard`，同样作用于 `/echo`、`/json`）**——缺少
  `X-App: go-spring` 时在握手前返回 `403`。
