# starter-websocket-coder

[English](README.md) | [中文](README_CN.md)

`starter-websocket-coder` contributes the framework-neutral WebSocket upgrade
capability (`go-spring.org/cloud/websocket.Upgrader`) implemented with
[coder/websocket](https://github.com/coder/websocket). Business code depends on
the capability, not on coder; switching to another backend is a configuration
change.

It does **not** own an HTTP server or a listening port: a WebSocket connection
is an HTTP `Upgrade`, so mount your WebSocket routes onto whatever HTTP server
the application already runs.

## Installation

```bash
go get go-spring.org/starter-websocket-coder
```

## Quick Start

### 1. Import the package

A blank import is enough -- its `init()` registers one capability bean per
`spring.websocket.<name>` entry whose `backend` is `coder`:

```go
import _ "go-spring.org/starter-websocket-coder"
```

### 2. Configure an instance

```properties
spring.websocket.ws.backend=coder
spring.websocket.ws.subprotocols=echo.v1
spring.websocket.ws.insecure-skip-verify=false
spring.websocket.ws.origin-patterns=chat.example.com
spring.websocket.ws.compression-mode=0
spring.websocket.ws.compression-threshold=0
```

### 3. Mount WebSocket routes on an HTTP server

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

Because WebSocket connections are long-lived, disable the HTTP server's
read/write timeouts so they are not cut mid-stream:

```properties
spring.http.server.read-timeout=0
spring.http.server.write-timeout=0
spring.http.server.idle-timeout=0
```

## Raw options (escape hatch)

coder/websocket has no `Upgrader` object: the server upgrade is the free
function `websocket.Accept(w, r, *AcceptOptions)`. Each instance therefore also
registers the raw `*websocket.AcceptOptions` under the same name, for
coder-specific tuning the capability does not model.

## Configuration

| Property | Default | Description |
| --- | --- | --- |
| `backend` | (required) | Must be `coder`; selects this implementation. |
| `subprotocols` | `` | Advertised subprotocols. |
| `insecure-skip-verify` | `false` | Skip the library's Origin verification (testing only). |
| `origin-patterns` | `` | Allowed Origin patterns. |
| `compression-mode` | `0` | coder's compression mode. |
| `compression-threshold` | `0` | Minimum payload size for compression. |

## Core Features

The [example](example/main.go) demonstrates three end-to-end features, each
asserted by the in-process `runTest` client:

* **Text echo (`/echo`)** — upgrade through the capability and echo each
  message via `conn.Read(ctx)` / `conn.Write(ctx, mt, msg)`.
* **JSON echo (`/json`)** — same capability with `encoding/json`.
* **HTTP middleware guard (`/guard`, applied to `/echo` and `/json` too)** —
  returns `403 Forbidden` before the handshake unless the request carries
  `X-App: go-spring`.
