# starter-websocket-gorilla

[English](README.md) | [中文](README_CN.md)

`starter-websocket-gorilla` 提供框架中立的 WebSocket 升级能力
（`go-spring.org/cloud/websocket.Upgrader`），由
[gorilla/websocket](https://github.com/gorilla/websocket) 实现。业务代码只依赖能力接口，
换实现只改配置。

它**不拥有** HTTP server 和监听端口：WebSocket 连接本质是一次 HTTP `Upgrade`，把路由挂到
应用已有的 HTTP server 上即可（net/http、gin、echo、hertz……）。

## 安装

```bash
go get go-spring.org/starter-websocket-gorilla
```

## 快速开始

### 1. 引入包

空导入即可——`init()` 会为每个 `backend=gorilla` 的 `spring.websocket.<name>`
条目注册一个能力 bean：

```go
import _ "go-spring.org/starter-websocket-gorilla"
```

### 2. 配置实例

`spring.websocket.<name>` 下每个条目都是一个实例；`backend` 选择实现，其余 key 调本后端：

```properties
spring.websocket.ws.backend=gorilla
spring.websocket.ws.handshake-timeout=10s
spring.websocket.ws.read-buffer-size=1024
spring.websocket.ws.write-buffer-size=1024
# 开启 permessage-deflate 压缩。
spring.websocket.ws.enable-compression=false
# 服务端通告的子协议，握手时按顺序协商。
spring.websocket.ws.subprotocols=
# 按请求 Origin 头匹配的白名单；为空保持 gorilla 默认同源策略，单个 "*" 接受任意来源。
spring.websocket.ws.allowed-origins=
```

### 3. 把 WebSocket 路由挂到 HTTP server

在注册 HTTP 路由的地方注入能力接口（`go-spring.org/cloud/websocket`）。示例通过提供自定义
`*gs.HttpServeMux` 挂到内置 gs HTTP server：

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

// Echo 通过能力接口收发：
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

## 原生客户端（逃生口）

每个实例还会以同名注册 gorilla 的 `*websocket.Upgrader`，用于能力接口未建模的
gorilla 私有调优（自定义 `CheckOrigin`、`Error` 等）。直接通过它升级不受能力契约约束。

## 配置项

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `backend` | （必填） | 必须为 `gorilla`，选择本实现。 |
| `handshake-timeout` | `10s` | 握手超时。 |
| `read-buffer-size` / `write-buffer-size` | `1024` | 每连接缓冲区。 |
| `enable-compression` | `false` | 开启 permessage-deflate。 |
| `subprotocols` | `` | 通告的子协议，按顺序协商。 |
| `allowed-origins` | `` | Origin 白名单；为空保持 gorilla 同源策略，`*` 接受任意来源。 |

## 核心功能

[example](example/main.go) 演示三项端到端能力，均由进程内 `runTest` 客户端断言：

* **文本 echo（`/echo`）**——升级请求，并通过 `conn.Read(ctx)` /
  `conn.Write(ctx, mt, msg)` 回显。
* **JSON echo（`/json`）**——同一能力接口 + `encoding/json` 收发。
* **HTTP 中间件守卫（`/guard`，同样作用于 `/echo`、`/json`）**——`requireApp` 在握手前
  对缺少 `X-App: go-spring` 的请求返回 `403`；`runTest` 覆盖通过与拒绝两条路径。
