# starter-websocket-gorilla

[English](README.md) | [中文](README_CN.md)

`starter-websocket-gorilla` contributes the framework-neutral WebSocket upgrade
capability (``go-spring.org/cloud/websocket`.Upgrader`) implemented with
[gorilla/websocket](https://github.com/gorilla/websocket). Business code
depends on the capability, not on gorilla; switching to another backend is a
configuration change.

It does **not** own an HTTP server or a listening port: a WebSocket connection
is an HTTP `Upgrade`, so mount your WebSocket routes onto whatever HTTP server
the application already runs (net/http, gin, echo, hertz, ...).

## Installation

```bash
go get go-spring.org/starter-websocket-gorilla
```

## Quick Start

### 1. Import the package

A blank import is enough -- its `init()` registers one capability bean per
`spring.websocket.<name>` entry whose `backend` is `gorilla`:

```go
import _ "go-spring.org/starter-websocket-gorilla"
```

### 2. Configure an instance

Every entry under `spring.websocket.<name>` is one instance. `backend` selects
the implementation; the rest tunes this backend:

```properties
spring.websocket.ws.backend=gorilla
spring.websocket.ws.handshake-timeout=10s
spring.websocket.ws.read-buffer-size=1024
spring.websocket.ws.write-buffer-size=1024
# Enable permessage-deflate compression.
spring.websocket.ws.enable-compression=false
# Subprotocols the server advertises, negotiated in order during the handshake.
spring.websocket.ws.subprotocols=
# Origin allowlist matched against the request's Origin header. Empty keeps
# gorilla's default same-origin policy; a single "*" accepts any origin.
spring.websocket.ws.allowed-origins=
```

### 3. Mount WebSocket routes on an HTTP server

Inject the capability (`go-spring.org/cloud/websocket`) wherever you register
HTTP routes. The example mounts routes on the built-in gs HTTP server by
providing a custom `*gs.HttpServeMux`:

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

// Echo reads and writes through the capability:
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

## Raw client (escape hatch)

Each instance also registers gorilla's `*websocket.Upgrader` under the same
name, for gorilla-specific tuning (custom `CheckOrigin`, `Error`, ...) that the
capability does not model. Publishing/upgrading through it directly is outside
the capability.

## Configuration

| Property | Default | Description |
| --- | --- | --- |
| `backend` | (required) | Must be `gorilla`; selects this implementation. |
| `handshake-timeout` | `10s` | Handshake deadline. |
| `read-buffer-size` / `write-buffer-size` | `1024` | Per-connection buffers. |
| `enable-compression` | `false` | Enable permessage-deflate. |
| `subprotocols` | `` | Advertised subprotocols, negotiated in order. |
| `allowed-origins` | `` | Origin allowlist; empty keeps gorilla's same-origin policy, `*` accepts any. |

## Core Features

The [example](example/main.go) demonstrates three end-to-end features, each
asserted by the in-process `runTest` client:

* **Text echo (`/echo`)** — upgrades the request and echoes each message
  through `conn.Read(ctx)` / `conn.Write(ctx, mt, msg)`.
* **JSON echo (`/json`)** — reads and writes the same capability with
  `encoding/json`.
* **HTTP middleware guard (`/guard`, applied to `/echo` and `/json` too)** —
  a `requireApp` middleware returns `403 Forbidden` before the handshake unless
  the request carries `X-App: go-spring`. `runTest` asserts both paths.
